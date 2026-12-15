package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres/migrations"
)

// expectedMigrationVersions lists the embedded migration versions this build
// expects to be applied, sorted ascending.
func expectedMigrationVersions(t *testing.T) []int64 {
	t.Helper()
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	versions := make([]int64, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, err := strconv.ParseInt(strings.SplitN(entry.Name(), "_", 2)[0], 10, 64)
		if err != nil {
			t.Fatalf("invalid migration filename %s: %v", entry.Name(), err)
		}
		if version <= migrations.CurrentSchemaVersion {
			versions = append(versions, version)
		}
	}
	slices.Sort(versions)
	return versions
}

// TestMigrationsFromZeroAreCompleteAndRerunIsNoOp proves a fresh schema reaches
// CurrentSchemaVersion, records every embedded migration exactly once, and that
// running the migrations again changes neither the ledger nor the schema.
func TestMigrationsFromZeroAreCompleteAndRerunIsNoOp(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	schema := fmt.Sprintf("mm_migrations_zero_%d", time.Now().UnixNano())
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanup, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()

	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	store, err := Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if err := Migrate(ctx, store.Pool); err != nil {
		t.Fatalf("migrate from zero: %v", err)
	}
	if version, err := SchemaVersion(ctx, store.Pool); err != nil || version != CurrentSchemaVersion {
		t.Fatalf("version after migrate = %d, %v; want %d", version, err, CurrentSchemaVersion)
	}

	type appliedMigration struct {
		version   int64
		appliedAt time.Time
	}
	readLedger := func() []appliedMigration {
		rows, err := store.Pool.Query(ctx, `SELECT version, applied_at FROM schema_migrations ORDER BY version`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var ledger []appliedMigration
		for rows.Next() {
			var row appliedMigration
			if err := rows.Scan(&row.version, &row.appliedAt); err != nil {
				t.Fatal(err)
			}
			ledger = append(ledger, row)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return ledger
	}
	appliedVersions := func(ledger []appliedMigration) []int64 {
		versions := make([]int64, 0, len(ledger))
		for _, row := range ledger {
			versions = append(versions, row.version)
		}
		return versions
	}
	schemaShape := func() string {
		var shape string
		if err := store.Pool.QueryRow(ctx, `
			SELECT COALESCE(string_agg(
				format('%s.%s.%s:%s', table_name, column_name, data_type, is_nullable),
				',' ORDER BY table_name, ordinal_position), '')
			FROM information_schema.columns
			WHERE table_schema = current_schema()`).Scan(&shape); err != nil {
			t.Fatal(err)
		}
		return shape
	}

	firstLedger := readLedger()
	if want := expectedMigrationVersions(t); !slices.Equal(appliedVersions(firstLedger), want) {
		t.Fatalf("applied migrations = %v, want %v", appliedVersions(firstLedger), want)
	}
	if last := firstLedger[len(firstLedger)-1]; last.version != CurrentSchemaVersion {
		t.Fatalf("last applied migration = %d, want %d", last.version, CurrentSchemaVersion)
	}
	firstShape := schemaShape()

	if err := Migrate(ctx, store.Pool); err != nil {
		t.Fatalf("re-run migrate: %v", err)
	}
	secondLedger := readLedger()
	if !slices.Equal(appliedVersions(secondLedger), appliedVersions(firstLedger)) {
		t.Fatalf("re-run applied migrations = %v, want %v", appliedVersions(secondLedger), appliedVersions(firstLedger))
	}
	for i := range firstLedger {
		if !secondLedger[i].appliedAt.Equal(firstLedger[i].appliedAt) {
			t.Fatalf("re-run re-recorded migration %d (applied_at %s -> %s)", firstLedger[i].version, firstLedger[i].appliedAt, secondLedger[i].appliedAt)
		}
	}
	if secondShape := schemaShape(); secondShape != firstShape {
		t.Fatal("re-run changed the schema shape")
	}
	if version, err := SchemaVersion(ctx, store.Pool); err != nil || version != CurrentSchemaVersion {
		t.Fatalf("version after re-run = %d, %v; want %d", version, err, CurrentSchemaVersion)
	}
}
