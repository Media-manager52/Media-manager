package notices

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/postgres/migrations"
)

func TestIndexerFailingNoticeSentOncePerDay(t *testing.T) {
	store, ctx := isolatedNoticesStore(t)
	failingIndexer, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "newznab", Name: "Failing test indexer", Enabled: true, Config: json.RawMessage(`{"base_url":"https://indexer.invalid/api"}`), SecretRef: "NEWZNAB_TEST_API_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	recentIndexer, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "newznab", Name: "Recently failing indexer", Enabled: true, Config: json.RawMessage(`{"base_url":"https://recent-indexer.invalid/api"}`), SecretRef: "NEWZNAB_TEST_API_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{failingIndexer.ID.String(), recentIndexer.ID.String()} {
		if _, err := store.Pool.Exec(ctx, `UPDATE integration_instances SET enabled=true,config=jsonb_set(config,'{mode_verified}','true') WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	if _, err := store.Pool.Exec(ctx, `INSERT INTO indexer_budget_state(indexer_instance_id,minimum_interval_ms,consecutive_failure,last_outcome,last_outcome_at,failing_since,revision,updated_at) VALUES($1,0,3,'failure',$2,$2,1,$2)`, failingIndexer.ID.String(), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO indexer_budget_state(indexer_instance_id,minimum_interval_ms,consecutive_failure,last_outcome,last_outcome_at,failing_since,revision,updated_at) VALUES($1,0,1,'failure',$2,$2,1,$2)`, recentIndexer.ID.String(), now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}

	service := NewService(Config{
		Store:            store,
		Now:              func() time.Time { return now },
		CatalogLogs:      []CatalogLog{},
		CertificateFiles: []string{},
	})

	feed, err := service.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Notices) != 1 || feed.Notices[0].Code != "indexer_failing" || feed.Notices[0].Level != LevelError || feed.Notices[0].Href != "/kilder" || !strings.Contains(feed.Notices[0].Detail, failingIndexer.Name) {
		t.Fatalf("current notices = %+v, want only the failing indexer %q", feed.Notices, failingIndexer.Name)
	}

	if err := service.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if got := noticeAuditEventCount(t, ctx, store); got != 1 {
		t.Fatalf("audit events after first send = %d, want 1", got)
	}

	if err := service.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if got := noticeAuditEventCount(t, ctx, store); got != 1 {
		t.Fatalf("audit events after second send on the same day = %d, want 1", got)
	}

	now = now.Add(24 * time.Hour)
	if _, err := store.Pool.Exec(ctx, `UPDATE indexer_budget_state SET failing_since=$2,last_outcome_at=$2,updated_at=$2 WHERE indexer_instance_id=$1`, recentIndexer.ID.String(), now.Add(-30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := service.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if got := noticeAuditEventCount(t, ctx, store); got != 2 {
		t.Fatalf("audit events after the next-day send = %d, want 2", got)
	}
}

func noticeAuditEventCount(t *testing.T, ctx context.Context, store *postgres.Store) int {
	t.Helper()
	var count int
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='notice.indexer_failing'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func isolatedNoticesStore(t *testing.T) (*postgres.Store, context.Context) {
	t.Helper()
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	schema := "mm_indexer_notices_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	store, err := postgres.Open(ctx, parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(ctx, store.Pool); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		store.Close()
		cleanup, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanup, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
		admin.Close()
	})
	return store, ctx
}
