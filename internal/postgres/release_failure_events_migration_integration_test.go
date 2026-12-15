package postgres

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"uuid"
)

// TestReleaseFailureEventMigrationBackfillsCurrentCache proves migration 0086
// copies dead and blocked rows that are still in the mutable health cache into
// the durable failure history, and leaves probed rows out.
func TestReleaseFailureEventMigrationBackfillsCurrentCache(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := "mm_failure_events_migration_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	if err := migrateThrough(ctx, store.Pool, 85); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_release_health(profile,health_key,status,indexer_name,release_title,recorded_at,expires_at) VALUES
		('main','cache-dead','dead','Name','Dead',$1,$2),
		('main','cache-blocked','blocked','Name','Blocked',$1,$2),
		('main','cache-probed','probed','','',$1,$2)`, now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := migrateThrough(ctx, store.Pool, 86); err != nil {
		t.Fatal(err)
	}
	rows, err := store.Pool.Query(ctx, `SELECT health_key, status FROM stream_release_failure_events ORDER BY health_key`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var key, status string
		if err := rows.Scan(&key, &status); err != nil {
			t.Fatal(err)
		}
		got[key] = status
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["cache-dead"] != "dead" || got["cache-blocked"] != "blocked" {
		t.Fatalf("backfilled failure events = %v, want the dead and blocked cache rows only", got)
	}
}
