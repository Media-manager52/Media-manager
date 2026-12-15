package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

// TestOwnerDigestReadsWindowAndQueuesNotificationDetail proves the daily
// owner digest only reads reports and automatic actions from its window and
// reaches the existing notification destinations with the plain Danish body.
func TestOwnerDigestReadsWindowAndQueuesNotificationDetail(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	oldTicket, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		Viewer: "Liv", Profile: "main", Title: "Gammel", Category: "other",
	}, now.Add(-25*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSupportAction(ctx, oldTicket.ID, streamingstore.SupportAction{
		Kind: "language_check", Status: "applied", Detail: "For gammel handling.",
	}, "", now.Add(-25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	ticket, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		Viewer: "Liv", Profile: "main", Title: "Frost", Category: "danish_audio", Message: "Ingen lyd", Season: 1, Episode: 2,
	}, now.Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSupportAction(ctx, ticket.ID, streamingstore.SupportAction{
		Kind: "ban_release", Status: "applied", Release: "Frost.2013.ENGLISH.1080p",
		Detail: "Udgaven er skjult for denne titel.",
	}, "", now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	reports, actions, err := store.OwnerDigest(ctx, now.Add(-24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Title != "Frost" || reports[0].Season != 1 || reports[0].Episode != 2 || reports[0].Message != "Ingen lyd" {
		t.Fatalf("reports = %+v", reports)
	}
	if len(actions) != 1 || actions[0].ReportTitle != "Frost" || actions[0].Kind != "ban_release" || actions[0].Detail == "" {
		t.Fatalf("actions = %+v", actions)
	}

	destination, err := store.CreateNotificationDestination(ctx, NotificationDestination{
		Name: "Digest test", Endpoint: "https://notify.invalid/hook", Enabled: true, Events: []string{"notice.owner_digest"},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	detail := []byte(`{"title":"Daglig oversigt fra Media Manager","body":"Nye fejlrapporter: Frost"}`)
	sent, err := store.ClaimOwnerNoticeSend(ctx, "owner_digest", "2026-12-15", now, "notice.owner_digest", detail, "owner_digest", "")
	if err != nil || !sent {
		t.Fatalf("claim = %t, err=%v", sent, err)
	}
	var payload []byte
	if err := store.Pool.QueryRow(ctx, `SELECT payload FROM notification_deliveries WHERE destination_id=$1 AND audit_event_id=(SELECT id FROM audit_events WHERE action='notice.owner_digest')`, destination.ID.String()).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), "Nye fejlrapporter: Frost") {
		t.Fatalf("payload = %s", payload)
	}
}
