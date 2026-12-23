package backups

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

type fakeCommandRunner struct{ commands []string }

type failingVerifyRunner struct{ fakeCommandRunner }

func (runner *failingVerifyRunner) Run(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	if name == "psql" {
		runner.commands = append(runner.commands, name)
		return nil, fmt.Errorf("restore verification failed")
	}
	return runner.fakeCommandRunner.Run(ctx, name, arguments...)
}

func (runner *fakeCommandRunner) Run(_ context.Context, name string, arguments ...string) ([]byte, error) {
	runner.commands = append(runner.commands, name)
	if name == "pg_dump" {
		index := slices.Index(arguments, "--file")
		if index < 0 || index+1 >= len(arguments) {
			return nil, os.ErrInvalid
		}
		return nil, os.WriteFile(arguments[index+1], []byte("bounded fake PostgreSQL custom dump"), 0o600)
	}
	if name == "psql" {
		return []byte(fmt.Sprintf("%d\n", postgres.CurrentSchemaVersion)), nil
	}
	return nil, nil
}

func TestCreateAndVerifyUsesIsolatedRestoreLifecycle(t *testing.T) {
	directory := t.TempDir()
	runner := &fakeCommandRunner{}
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	service := &Service{Directory: directory, ResolveSecret: func(reference string) (string, error) {
		if reference != KeyReference {
			t.Fatalf("key reference=%q", reference)
		}
		return key, nil
	}, Runner: runner}
	id := uuid.NewV7()
	filename, size, checksum, schemaVersion, err := service.createAndVerify(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if filename == id.String()+".mmbackup" || !isBackupFilename(id, filename) || size < 1 || len(checksum) != 64 || schemaVersion != postgres.CurrentSchemaVersion {
		t.Fatalf("filename=%q size=%d checksum=%q schema=%d", filename, size, checksum, schemaVersion)
	}
	if info, err := os.Stat(filepath.Join(directory, filename)); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("verified encrypted file info=%v err=%v", info, err)
	}
	if !slices.Equal(runner.commands, []string{"pg_dump", "dropdb", "createdb", "pg_restore", "psql", "dropdb"}) {
		t.Fatalf("commands=%v", runner.commands)
	}
}

// A restart during the restore check used to leave the fixed-name verification
// database and the temporary dumps behind; every later attempt then failed at
// createdb. A new attempt must drop the leftover
// database first and remove temporary files older than the handler limit.
func TestCreateAndVerifyRecoversFromKilledAttempt(t *testing.T) {
	directory := t.TempDir()
	old := time.Now().Add(-staleTemporaryAge - time.Minute)
	stale := []string{".backup-1.dump", ".backup-2.encrypted", ".verify-3.dump"}
	for _, name := range append(stale, ".verify-fresh.dump", "kept.mmbackup") {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(stale, name) || name == "kept.mmbackup" {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	runner := &fakeCommandRunner{}
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	service := &Service{Directory: directory, ResolveSecret: func(string) (string, error) { return key, nil }, Runner: runner}
	if _, _, _, _, err := service.createAndVerify(context.Background(), uuid.NewV7()); err != nil {
		t.Fatal(err)
	}
	if index := slices.Index(runner.commands, "createdb"); index < 1 || runner.commands[index-1] != "dropdb" {
		t.Fatalf("leftover verification database is not dropped before createdb: %v", runner.commands)
	}
	for _, name := range stale {
		if _, err := os.Stat(filepath.Join(directory, name)); !os.IsNotExist(err) {
			t.Fatalf("stale %s still exists: %v", name, err)
		}
	}
	for _, name := range []string{".verify-fresh.dump", "kept.mmbackup"} {
		if _, err := os.Stat(filepath.Join(directory, name)); err != nil {
			t.Fatalf("%s must be kept: %v", name, err)
		}
	}
}

// A failed or unverified new backup must never remove an existing verified
// backup file from the directory.
func TestFailedVerificationKeepsExistingVerifiedBackupFile(t *testing.T) {
	directory := t.TempDir()
	existing := uuid.NewV7().String() + ".mmbackup"
	contents := []byte("existing verified backup")
	if err := os.WriteFile(filepath.Join(directory, existing), contents, 0o600); err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	service := &Service{Directory: directory, ResolveSecret: func(string) (string, error) { return key, nil }, Runner: &failingVerifyRunner{}}
	if _, _, _, _, err := service.createAndVerify(context.Background(), uuid.NewV7()); err == nil {
		t.Fatal("restore verification failure must fail the backup")
	}
	got, err := os.ReadFile(filepath.Join(directory, existing))
	if err != nil || string(got) != string(contents) {
		t.Fatalf("existing verified backup got=%q err=%v", got, err)
	}
	// Nor may the failed copy stay: a server that restarts into the same
	// failure would fill the disk.
	left, err := os.ReadDir(directory)
	if err != nil || len(left) != 1 {
		t.Fatalf("a failed backup left files behind: %v %v", left, err)
	}
}

// A restored database holds the record of the backup it came from as still
// running, so it makes that backup again; the file it came from must survive.
func TestBackupMadeAgainKeepsTheEarlierFile(t *testing.T) {
	id := uuid.NewV7()
	first := backupFilename(id, time.Date(2026, 12, 23, 2, 30, 0, 0, time.UTC))
	again := backupFilename(id, time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC))
	if first == again || first != id.String()+"-20261223T023000Z.mmbackup" {
		t.Fatalf("first=%q again=%q", first, again)
	}
	for name, want := range map[string]bool{
		first: true, again: true, id.String() + ".mmbackup": true,
		uuid.NewV7().String() + ".mmbackup": false, id.String() + "-other.mmbackup": false,
		id.String() + "20261223T023000Z.mmbackup": false, id.String(): false, "../" + first: false,
	} {
		if got := isBackupFilename(id, name); got != want {
			t.Errorf("isBackupFilename(%q)=%v want %v", name, got, want)
		}
	}
}
