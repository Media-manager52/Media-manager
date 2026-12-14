package postgres

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres/migrations"
	"uuid"
)

// TestViewerTeenProfileMigrationKeepsEveryAddress proves migration 0078 turns
// existing kids viewers into teen (their address kept the teen section), and
// that only Unge <-> Børn can be switched afterwards.
func TestViewerTeenProfileMigrationKeepsEveryAddress(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	schema := "mm_teen_migration_" + strings.ReplaceAll(uuid.New().String(), "-", "")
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
	if err := migrateThrough(ctx, store.Pool, 77); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	for i, viewer := range []struct{ name, profile string }{{"Mor", "main"}, {"Liv", "kids"}, {"Unge", "kids"}} {
		hash := sha256.Sum256([]byte(viewer.name))
		cipher := make([]byte, 64)
		cipher[0] = byte(i + 1)
		if _, err := store.Pool.Exec(ctx, `INSERT INTO streaming_viewers(id,name,profile,token_hash,token_ciphertext,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$6)`,
			uuid.NewV7().String(), viewer.name, viewer.profile, hash[:], cipher, now); err != nil {
			t.Fatalf("insert %s: %v", viewer.name, err)
		}
	}
	if err := migrateThrough(ctx, store.Pool, 78); err != nil {
		t.Fatal(err)
	}
	profiles := map[string]string{}
	rows, err := store.Pool.Query(ctx, `SELECT name, profile FROM streaming_viewers`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, profile string
		if err := rows.Scan(&name, &profile); err != nil {
			t.Fatal(err)
		}
		profiles[name] = profile
	}
	rows.Close()
	if profiles["Mor"] != "main" || profiles["Liv"] != "teen" || profiles["Unge"] != "teen" {
		t.Fatalf("profiles after 0078 = %v", profiles)
	}

	// The store below needs the whole current schema.
	if err := migrateThrough(ctx, store.Pool, migrations.CurrentSchemaVersion); err != nil {
		t.Fatal(err)
	}
	kids, teen, mainProfile := "kids", "teen", "main"
	updated, err := store.UpdateStreamingViewer(ctx, "liv", nil, nil, nil, nil, &kids, nil, now.Add(time.Minute))
	if err != nil || updated.Profile != "kids" {
		t.Fatalf("Liv -> kids = %+v, %v", updated, err)
	}
	if updated, err = store.UpdateStreamingViewer(ctx, "Liv", nil, nil, nil, nil, &teen, nil, now.Add(2*time.Minute)); err != nil || updated.Profile != "teen" {
		t.Fatalf("Liv -> teen = %+v, %v", updated, err)
	}
	if _, err := store.UpdateStreamingViewer(ctx, "Mor", nil, nil, nil, nil, &kids, nil, now.Add(3*time.Minute)); !errors.Is(err, ErrStreamingViewerInvalid) {
		t.Fatalf("Mor -> kids err = %v", err)
	}
	if _, err := store.UpdateStreamingViewer(ctx, "Unge", nil, nil, nil, nil, &mainProfile, nil, now.Add(4*time.Minute)); !errors.Is(err, ErrStreamingViewerInvalid) {
		t.Fatalf("Unge -> main err = %v", err)
	}
	if _, err := store.Pool.Exec(ctx, `UPDATE streaming_viewers SET profile='adult' WHERE name='Mor'`); err == nil {
		t.Fatal("constraint accepted an unknown profile")
	}
}
