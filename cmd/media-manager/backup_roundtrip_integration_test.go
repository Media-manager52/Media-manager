package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres"
)

const (
	backupRoundTripImage = "postgres:18.6-alpine3.24"
	backupRoundTripDB    = "media_manager"
	backupRoundTripPass  = "backup-roundtrip-test-only"
)

// TestEncryptedBackupWorkerRoundTripIntoFreshPostgres exercises the production
// backup worker against one throwaway PostgreSQL server, decrypts and restores
// its artifact into a second server, and compares every non-bookkeeping table.
// MEDIA_MANAGER_TEST_DATABASE_URL is an explicit opt-in: the test creates its
// own containers and does not connect to that URL. Without it, or without a
// usable Docker daemon, this deliberately skips in ordinary unit-test runs.
func TestEncryptedBackupWorkerRoundTripIntoFreshPostgres(t *testing.T) {
	if strings.TrimSpace(os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")) == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set; it opts in to this Docker round-trip test")
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker is not available")
	}
	checkDockerCtx, cancelCheckDocker := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelCheckDocker()
	if output, err := exec.CommandContext(checkDockerCtx, dockerPath, "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("Docker daemon is not available: %v (%s)", err, strings.TrimSpace(string(output)))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	backupDirectory := t.TempDir()
	sourceContainer, sourcePort := startBackupRoundTripPostgres(t, dockerPath, "source", backupDirectory)
	targetContainer, targetPort := startBackupRoundTripPostgres(t, dockerPath, "target", "")
	sourceURL := backupRoundTripURL(sourcePort, "postgres")

	source, err := postgres.Open(ctx, sourceURL)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := postgres.Migrate(ctx, source.Pool); err != nil {
		t.Fatalf("migrate source database: %v", err)
	}
	seedBackupRoundTripData(t, ctx, source.Pool)

	backupKeyBytes := bytes.Repeat([]byte{0x42}, 32)
	backupKey := base64.StdEncoding.EncodeToString(backupKeyBytes)
	toolDirectory := t.TempDir()
	writePostgresToolShims(t, dockerPath, toolDirectory, sourceContainer)

	workerEnvironment := backupRoundTripEnvironment(toolDirectory, sourceURL, backupDirectory, backupKey)
	worker := startBackupRoundTripWorker(t, workerEnvironment)
	record, err := source.CreateBackup(ctx, time.Now().UTC())
	if err != nil {
		t.Fatalf("queue owner backup: %v", err)
	}
	waitForBackupWorkerResult(t, ctx, source, record.ID, worker)
	waitForBackupOutboxAck(t, ctx, source, record.ID)
	if err := worker.stop(); err != nil {
		t.Fatalf("%v\n%s", err, worker.output.String())
	}
	if acknowledged, err := backupOutboxAcknowledged(ctx, source.Pool, uuid.New()); err != nil {
		t.Fatal(err)
	} else if acknowledged {
		t.Fatal("missing backup outbox event was reported as acknowledged")
	}

	verified, err := source.Backup(ctx, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if verified.State != "verified" || verified.Filename == "" || verified.SizeBytes == nil || *verified.SizeBytes < 1 {
		t.Fatalf("completed backup = %+v", verified)
	}
	artifact := filepath.Join(backupDirectory, verified.Filename)
	artifactInfo, err := os.Stat(artifact)
	if err != nil {
		t.Fatalf("stat verified backup: %v", err)
	}
	if artifactInfo.Size() != *verified.SizeBytes {
		t.Fatalf("backup file size = %d, record says %d", artifactInfo.Size(), *verified.SizeBytes)
	}

	dumpPath := filepath.Join(t.TempDir(), "media-manager.dump")
	runBackupRoundTripDecrypt(t, backupKey, artifact, dumpPath)
	dumpInfo, err := os.Stat(dumpPath)
	if err != nil || dumpInfo.Size() < 1 {
		t.Fatalf("decrypted dump is unavailable: %v", err)
	}

	runDocker(t, ctx, dockerPath, "cp", dumpPath, targetContainer+":/tmp/media-manager.dump")
	runDocker(t, ctx, dockerPath, "exec", "--env", "PGUSER=postgres", targetContainer,
		"createdb", "--template=template0", backupRoundTripDB)
	runDocker(t, ctx, dockerPath, "exec", "--env", "PGUSER=postgres", targetContainer,
		"pg_restore", "--exit-on-error", "--no-owner", "--no-privileges", "--dbname", backupRoundTripDB, "/tmp/media-manager.dump")

	target, err := postgres.Open(ctx, backupRoundTripURL(targetPort, backupRoundTripDB))
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := postgres.Migrate(ctx, target.Pool); err != nil {
		t.Fatalf("verify restored schema with migrate: %v", err)
	}
	schemaVersion, err := postgres.SchemaVersion(ctx, target.Pool)
	if err != nil || schemaVersion != postgres.CurrentSchemaVersion {
		t.Fatalf("restored schema version = %d, err=%v, want %d", schemaVersion, err, postgres.CurrentSchemaVersion)
	}

	sourceTables, err := snapshotBackupRoundTripDatabase(ctx, source.Pool)
	if err != nil {
		t.Fatal(err)
	}
	targetTables, err := snapshotBackupRoundTripDatabase(ctx, target.Pool)
	if err != nil {
		t.Fatal(err)
	}
	assertRepresentativeBackupData(t, sourceTables)
	compareBackupRoundTripTables(t, sourceTables, targetTables)
}

func TestBackupRoundTripProcessStopIsIdempotent(t *testing.T) {
	environment := replaceEnvironment(os.Environ(), "MM_BACKUP_ROUNDTRIP_HELPER", "wait")
	process := startBackupRoundTripWorker(t, environment)
	if err := process.stop(); err != nil {
		t.Fatal(err)
	}
	if err := process.stop(); err != nil {
		t.Fatalf("stop a second time: %v", err)
	}
}

// TestBackupRoundTripHelperProcess is both subprocess entry point used by the
// integration test. A normal unit-test run reaches the switch and returns.
func TestBackupRoundTripHelperProcess(t *testing.T) {
	switch os.Getenv("MM_BACKUP_ROUNDTRIP_HELPER") {
	case "worker":
		if err := runBackupWorker(); err != nil {
			t.Fatal(err)
		}
	case "wait":
		select {}
	case "decrypt":
		if err := decryptBackup([]string{os.Getenv("MM_BACKUP_INPUT"), os.Getenv("MM_BACKUP_OUTPUT")}); err != nil {
			t.Fatal(err)
		}
	}
}

func startBackupRoundTripPostgres(t *testing.T, dockerPath, role, backupDirectory string) (string, string) {
	t.Helper()
	name := "mm-backup-roundtrip-" + role + "-" + strings.ReplaceAll(uuid.New().String(), "-", "")
	args := []string{
		"run", "--detach", "--rm", "--name", name,
		"--env", "POSTGRES_USER=postgres",
		"--env", "POSTGRES_PASSWORD=" + backupRoundTripPass,
		"--env", "POSTGRES_DB=postgres",
		"--publish", "127.0.0.1::5432",
	}
	if backupDirectory != "" {
		args = append(args, "--volume", backupDirectory+":"+backupDirectory)
	}
	args = append(args, backupRoundTripImage)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	output, err := exec.CommandContext(ctx, dockerPath, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("start throwaway PostgreSQL container: %v\n%s", err, output)
	}
	container := strings.TrimSpace(string(output))
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		_ = exec.CommandContext(cleanupCtx, dockerPath, "rm", "--force", container).Run()
	})
	portOutput, err := exec.CommandContext(ctx, dockerPath, "port", container, "5432/tcp").CombinedOutput()
	if err != nil {
		t.Fatalf("find PostgreSQL port: %v\n%s", err, portOutput)
	}
	_, port, err := splitBackupRoundTripHostPort(strings.TrimSpace(string(portOutput)))
	if err != nil {
		t.Fatalf("parse PostgreSQL port %q: %v", portOutput, err)
	}
	url := backupRoundTripURL(port, "postgres")
	waitForBackupRoundTripPostgres(t, ctx, url)
	return container, port
}

func splitBackupRoundTripHostPort(raw string) (string, string, error) {
	line := strings.TrimSpace(strings.Split(raw, "\n")[0])
	separator := strings.LastIndexByte(line, ':')
	if separator < 0 || separator == len(line)-1 {
		return "", "", errors.New("missing host:port")
	}
	return line[:separator], line[separator+1:], nil
}

func waitForBackupRoundTripPostgres(t *testing.T, ctx context.Context, databaseURL string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	var lastErr error
	for time.Now().Before(deadline) {
		attemptCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		connection, err := pgx.Connect(attemptCtx, databaseURL)
		if err == nil {
			lastErr = connection.Ping(attemptCtx)
			_ = connection.Close(context.Background())
		} else {
			lastErr = err
		}
		cancel()
		if lastErr == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("throwaway PostgreSQL did not become ready: %v", lastErr)
}

func backupRoundTripURL(port, database string) string {
	return "postgres://postgres:" + backupRoundTripPass + "@127.0.0.1:" + port + "/" + url.PathEscape(database) + "?sslmode=disable"
}

func seedBackupRoundTripData(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	mainViewer, kidsViewer := uuid.New().String(), uuid.New().String()
	now := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	expires := now.Add(7 * 24 * time.Hour)
	insert := func(query string, arguments ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, arguments...); err != nil {
			t.Fatalf("seed representative data: %v", err)
		}
	}
	insert(`INSERT INTO streaming_viewers(id,name,profile,token_hash,token_ciphertext,dolby_vision,device,max_concurrent_streams,expires_at,created_at,updated_at) VALUES($1,'Liva','main',$2,$3,'yes','4k',2,NULL,$4,$4),($5,'Villads','kids',$6,$7,'','hd',1,$8,$4,$4)`,
		mainViewer, bytes.Repeat([]byte{0x11}, 32), bytes.Repeat([]byte{0x22}, 64), now,
		kidsViewer, bytes.Repeat([]byte{0x33}, 32), bytes.Repeat([]byte{0x44}, 64), expires)
	insert(`INSERT INTO support_tickets(id,viewer_id,viewer,profile,session_id,title,imdb_id,kind,season,episode,category,message,telemetry,status,reply,created_at,resolved_at) VALUES($1,$2,'Villads','kids','session-17','En film uden dansk tale','tt1234567','movie',0,0,'danish_audio','Den stoppede ved titlen','{"release":"Example.2026.1080p"}','resolved','Vi fandt en anden udgave.',$3,$4)`,
		uuid.New().String(), kidsViewer, now, now.Add(time.Hour))
	insert(`INSERT INTO catalog_versions(id,profile,definition,note,created_at) VALUES($1,'main',$2,'Før ferien',$3),($4,'kids',$5,'Kun film',$3)`,
		uuid.New().String(), `{"libraries":[{"id":"film","rows":["populaere"]}]}`, now,
		uuid.New().String(), `{"libraries":[{"id":"born","rows":["nye"]}]}`)
	insert(`INSERT INTO viewer_watchlist(viewer_id,imdb_id,kind,title,poster,year,added_at) VALUES($1,'tt1234567','movie','Feriefilm','https://images.example.test/feriefilm.jpg',2026,$2),($3,'tt7654321','series','Børnenes serie','',2025,$2)`,
		mainViewer, now, kidsViewer)
	insert(`INSERT INTO runtime_settings(key,value,updated_at) VALUES('modules',$1,$2),('streaming.shield',$3,$2)`,
		`{"plex":true,"streaming":true}`, now, `{"enabled":false}`)
}

func backupRoundTripEnvironment(toolDirectory, databaseURL, backupDirectory, backupKey string) []string {
	environment := os.Environ()
	for key, value := range map[string]string{
		"PATH":                       toolDirectory + string(os.PathListSeparator) + os.Getenv("PATH"),
		"DATABASE_URL":               databaseURL,
		"DATABASE_URL_FILE":          "",
		"BACKUP_ENCRYPTION_KEY":      backupKey,
		"BACKUP_ENCRYPTION_KEY_FILE": "",
		"BACKUP_DIRECTORY":           backupDirectory,
		"BACKUP_OFFSITE_KIND":        "",
		"MM_BACKUP_ROUNDTRIP_HELPER": "worker",
	} {
		environment = replaceEnvironment(environment, key, value)
	}
	return environment
}

func replaceEnvironment(environment []string, key, value string) []string {
	prefix := key + "="
	result := environment[:0]
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			result = append(result, entry)
		}
	}
	return append(result, prefix+value)
}

func writePostgresToolShims(t *testing.T, dockerPath, directory, container string) {
	t.Helper()
	uidGID := strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid())
	for _, tool := range []string{"pg_dump", "pg_restore", "createdb", "dropdb", "psql"} {
		script := "#!/bin/sh\nexec " + shellQuote(dockerPath) + " exec --user " + shellQuote(uidGID) +
			" --env PGUSER=postgres " + shellQuote(container) + " " + tool + " \"$@\"\n"
		path := filepath.Join(directory, tool)
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			t.Fatalf("write PostgreSQL command shim: %v", err)
		}
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

type backupRoundTripProcess struct {
	command *exec.Cmd
	output  *bytes.Buffer
	done    chan struct{}
	waitErr error

	stopOnce sync.Once
	stopErr  error
}

func startBackupRoundTripWorker(t *testing.T, environment []string) *backupRoundTripProcess {
	t.Helper()
	command := exec.Command(os.Args[0], "-test.run=^TestBackupRoundTripHelperProcess$")
	command.Env = environment
	output := &bytes.Buffer{}
	command.Stdout = output
	command.Stderr = output
	process := &backupRoundTripProcess{command: command, output: output, done: make(chan struct{})}
	if err := command.Start(); err != nil {
		t.Fatalf("start backup worker helper: %v", err)
	}
	t.Cleanup(func() {
		if err := process.stop(); err != nil {
			t.Errorf("%v\n%s", err, process.output.String())
		}
	})
	go func() {
		process.waitErr = command.Wait()
		close(process.done)
	}()
	return process
}

func waitForBackupWorkerResult(t *testing.T, ctx context.Context, store *postgres.Store, id uuid.UUID, process *backupRoundTripProcess) {
	t.Helper()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-process.done:
			t.Fatalf("backup worker exited before the backup completed: %v\n%s", process.waitErr, process.output.String())
		case <-ctx.Done():
			_ = process.stop()
			t.Fatalf("backup worker did not finish: %v\n%s", ctx.Err(), process.output.String())
		case <-ticker.C:
			record, err := store.Backup(ctx, id)
			if err != nil {
				continue
			}
			switch record.State {
			case "verified":
				return
			case "failed":
				_ = process.stop()
				t.Fatalf("backup failed: %s\n%s", record.LastError, process.output.String())
			}
		}
	}
}

func backupOutboxAcknowledged(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) (bool, error) {
	var matching, acknowledged int64
	err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE completed_at IS NOT NULL) FROM outbox_events WHERE aggregate_type='backup' AND aggregate_id=$1 AND event_type='backup.create_requested'`, id.String()).Scan(&matching, &acknowledged)
	return matching > 0 && acknowledged == matching, err
}

func waitForBackupOutboxAck(t *testing.T, ctx context.Context, store *postgres.Store, id uuid.UUID) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		completed, err := backupOutboxAcknowledged(ctx, store.Pool, id)
		if err != nil {
			t.Fatal(err)
		}
		if completed {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("backup worker did not acknowledge its completed event")
}

func (process *backupRoundTripProcess) stop() error {
	process.stopOnce.Do(func() {
		select {
		case <-process.done:
			return
		default:
		}
		signalErr := process.command.Process.Signal(syscall.SIGTERM)
		select {
		case <-process.done:
			if signalErr != nil && !errors.Is(signalErr, os.ErrProcessDone) {
				process.stopErr = fmt.Errorf("signal backup worker: %w", signalErr)
			}
		case <-time.After(30 * time.Second):
			_ = process.command.Process.Kill()
			<-process.done
			process.stopErr = errors.New("backup worker did not stop after SIGTERM")
		}
	})
	return process.stopErr
}

func runBackupRoundTripDecrypt(t *testing.T, key, input, output string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBackupRoundTripHelperProcess$")
	command.Env = replaceEnvironment(os.Environ(), "BACKUP_ENCRYPTION_KEY", key)
	command.Env = replaceEnvironment(command.Env, "BACKUP_ENCRYPTION_KEY_FILE", "")
	command.Env = replaceEnvironment(command.Env, "MM_BACKUP_ROUNDTRIP_HELPER", "decrypt")
	command.Env = replaceEnvironment(command.Env, "MM_BACKUP_INPUT", input)
	command.Env = replaceEnvironment(command.Env, "MM_BACKUP_OUTPUT", output)
	if combined, err := command.CombinedOutput(); err != nil {
		t.Fatalf("decrypt backup through backup-decrypt entry point: %v\n%s", err, combined)
	}
}

func runDocker(t *testing.T, ctx context.Context, dockerPath string, arguments ...string) {
	t.Helper()
	if output, err := exec.CommandContext(ctx, dockerPath, arguments...).CombinedOutput(); err != nil {
		t.Fatalf("docker %s: %v\n%s", strings.Join(arguments[:min(2, len(arguments))], " "), err, output)
	}
}

type backupRoundTripTable struct {
	rows  int64
	value string
}

var backupRoundTripBookkeepingTables = map[string]bool{
	"audit_events":   true,
	"backup_records": true,
	"outbox_events":  true,
}

func snapshotBackupRoundTripDatabase(ctx context.Context, pool *pgxpool.Pool) (map[string]backupRoundTripTable, error) {
	rows, err := pool.Query(ctx, `SELECT tablename FROM pg_catalog.pg_tables WHERE schemaname='public' ORDER BY tablename`)
	if err != nil {
		return nil, err
	}
	tables := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		tables = append(tables, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make(map[string]backupRoundTripTable, len(tables))
	for _, table := range tables {
		if backupRoundTripBookkeepingTables[table] {
			continue
		}
		qualified := pgx.Identifier{"public", table}.Sanitize()
		var count int64
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+qualified).Scan(&count); err != nil {
			return nil, fmt.Errorf("count %s: %w", table, err)
		}
		var value string
		query := "SELECT COALESCE(jsonb_agg(to_jsonb(entry) ORDER BY to_jsonb(entry)::text), '[]'::jsonb)::text FROM " + qualified + " AS entry"
		if err := pool.QueryRow(ctx, query).Scan(&value); err != nil {
			return nil, fmt.Errorf("read rows from %s: %w", table, err)
		}
		result[table] = backupRoundTripTable{rows: count, value: value}
	}
	return result, nil
}

func assertRepresentativeBackupData(t *testing.T, tables map[string]backupRoundTripTable) {
	t.Helper()
	for table, want := range map[string]int64{
		"streaming_viewers": 2,
		"support_tickets":   1,
		"catalog_versions":  2,
		"viewer_watchlist":  2,
		"runtime_settings":  2,
	} {
		if tables[table].rows != want {
			t.Fatalf("seeded %s has %d rows, want %d", table, tables[table].rows, want)
		}
	}
}

func compareBackupRoundTripTables(t *testing.T, source, restored map[string]backupRoundTripTable) {
	t.Helper()
	for table, sourceTable := range source {
		restoredTable, ok := restored[table]
		if !ok {
			t.Errorf("restored database is missing table %s", table)
			continue
		}
		if restoredTable.rows != sourceTable.rows {
			t.Errorf("restored %s has %d rows, source has %d", table, restoredTable.rows, sourceTable.rows)
			continue
		}
		if restoredTable.value != sourceTable.value {
			t.Errorf("restored %s rows differ from the source database", table)
		}
	}
	for table := range restored {
		if _, ok := source[table]; !ok {
			t.Errorf("restored database has unexpected table %s", table)
		}
	}
}
