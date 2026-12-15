package notices

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStreamLimitConditionRequiresRefusalsAndNamesViewer(t *testing.T) {
	if _, ok := StreamLimitCondition(nil); ok {
		t.Fatal("no refusals must not create a notice")
	}
	if _, ok := StreamLimitCondition([]StreamLimitRefusal{{Viewer: "Liv", Count: 0}}); ok {
		t.Fatal("zero count must not create a notice")
	}
	item, ok := StreamLimitCondition([]StreamLimitRefusal{{Viewer: "Liv", Count: 3}, {Viewer: "Far", Count: 1}})
	if !ok || item.Action != "notice.stream_limit_reached" || item.Level != LevelWarning || item.Href != "/indstillinger/stremio" {
		t.Fatalf("condition = %+v, ok=%t", item, ok)
	}
	for _, want := range []string{"4 afspilninger", "Liv", "Far", "Stremio og Nuvio"} {
		if !strings.Contains(item.Detail, want) {
			t.Fatalf("detail %q missing %q", item.Detail, want)
		}
	}
}

func TestStreamLimitNoticeAggregatesRefusalsAndSendsOncePerDay(t *testing.T) {
	store, ctx := isolatedNoticesStore(t)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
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
	for _, notice := range feed.Notices {
		if notice.Code == "stream_limit_reached" {
			t.Fatalf("notice without refusals: %+v", notice)
		}
	}

	if err := store.RecordStreamLimitRefusal(ctx, "Liv", now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStreamLimitRefusal(ctx, "Liv", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordStreamLimitRefusal(ctx, "Liv", now); err != nil {
		t.Fatal(err)
	}

	feed, err = service.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(feed.Notices) != 1 || feed.Notices[0].Code != "stream_limit_reached" || !strings.Contains(feed.Notices[0].Detail, "3 afspilninger") || !strings.Contains(feed.Notices[0].Detail, "Liv") || feed.Notices[0].Href != "/indstillinger/stremio" {
		t.Fatalf("notices = %+v", feed.Notices)
	}
	if err := service.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if err := service.Send(ctx); err != nil {
		t.Fatal(err)
	}
	if got := streamLimitAuditCount(t, ctx, service); got != 1 {
		t.Fatalf("audit events after two sends on one day = %d, want 1", got)
	}

	now = now.Add(26 * time.Hour)
	feed, err = service.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, notice := range feed.Notices {
		if notice.Code == "stream_limit_reached" {
			t.Fatalf("refusals older than 24 hours still show: %+v", notice)
		}
	}
}

func streamLimitAuditCount(t *testing.T, ctx context.Context, service *Service) int {
	t.Helper()
	var count int
	if err := service.cfg.Store.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='notice.stream_limit_reached'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
