package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

// TestSupportSelfHealingMigrationAndLifecycle proves a populated v84
// database keeps its owner ban and reports, accepts the new report choices,
// stores automatic actions with a viewer reply, can mark one undone, and
// stores/lifts title-scoped release bans and failed-release markings.
func TestSupportSelfHealingMigrationAndLifecycle(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL, 84)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	legacyTicketID := uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO support_tickets(id, viewer_id, viewer, profile, session_id, title, imdb_id, kind, season, episode, category, message, telemetry, status, created_at)
		VALUES($1,NULL,'Liv','kids','rec-1','Frost','tt2294629','movie',0,0,'danish_audio','','{}','open',$2)`, legacyTicketID.String(), now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO streaming_release_bans(title_key, release_title, reason, created_at) VALUES('frost2013english1080p','Frost.2013.ENGLISH.1080p','old owner ban',$1)`, now); err != nil {
		t.Fatal(err)
	}
	if err := migrateThrough(ctx, store.Pool, 85); err != nil {
		t.Fatalf("migrate v84 -> v85: %v", err)
	}

	legacy, err := store.ListSupportTickets(ctx, "open", 0)
	if err != nil || len(legacy) != 1 || len(legacy[0].Actions) != 0 {
		t.Fatalf("legacy report after migration = %+v, %v", legacy, err)
	}
	bans, err := store.ReleaseBans(ctx)
	if err != nil || len(bans) != 1 || bans[0].ReleaseKey != "frost2013english1080p" || bans[0].ScopeKind != "" {
		t.Fatalf("legacy ban after migration = %+v, %v", bans, err)
	}

	// New report choices are accepted by the database check.
	for _, category := range []string{"wrong_language", "wont_start"} {
		if _, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
			Viewer: "Liv", Profile: "kids", Title: "Frost", IMDb: "tt2294629", Kind: "movie", Category: category,
		}, now); err != nil {
			t.Fatalf("category %s: %v", category, err)
		}
	}

	action := streamingstore.SupportAction{
		Kind: "ban_release", Status: "applied", Release: "Frost.2013.ENGLISH.1080p", ReleaseKey: "frost2013english1080p",
		ScopeKey: "movie:tt2294629", ScopeKind: "movie", ScopeIMDb: "tt2294629", ScopeTitle: "Frost",
		Detail: "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder.", UndoKey: "frost2013english1080p|movie:tt2294629",
	}
	updated, err := store.AddSupportAction(ctx, legacyTicketID, action, "Næste gang viser vi en anden udgave.", now.Add(time.Minute))
	if err != nil || len(updated.Actions) != 1 || updated.Reply != "Næste gang viser vi en anden udgave." {
		t.Fatalf("add action = %+v, %v", updated, err)
	}
	actionID := updated.Actions[0].ID
	if actionID == "" || updated.Actions[0].CreatedAt.IsZero() {
		t.Fatalf("action identity/time missing: %+v", updated.Actions[0])
	}
	// A later automatic step never overwrites the person's reply.
	updated, err = store.AddSupportAction(ctx, legacyTicketID, streamingstore.SupportAction{Kind: "language_check", Status: "failed", Detail: "Kunne ikke måles."}, "En anden besked", now.Add(2*time.Minute))
	if err != nil || len(updated.Actions) != 2 || updated.Reply != "Næste gang viser vi en anden udgave." {
		t.Fatalf("second action = %+v, %v", updated, err)
	}
	updated, err = store.MarkSupportActionUndone(ctx, legacyTicketID, actionID, now.Add(3*time.Minute))
	if err != nil || updated.Actions[0].Status != "undone" || updated.Actions[0].UndoneAt == nil || updated.Actions[1].Status != "failed" {
		t.Fatalf("undo action = %+v, %v", updated, err)
	}
	if _, err := store.MarkSupportActionUndone(ctx, legacyTicketID, "missing", now); !errors.Is(err, streamingstore.ErrSupportActionNotFound) {
		t.Fatalf("unknown action err = %v", err)
	}
	if got, err := store.GetSupportTicket(ctx, legacyTicketID); err != nil || len(got.Actions) != 2 {
		t.Fatalf("get report = %+v, %v", got, err)
	}

	// A title-scoped ban shares the release ban table without affecting the
	// legacy global ban.
	if err := store.AddReleaseBan(ctx, streamingstore.ReleaseBan{
		TitleKey: "frost2013english1080p|movie:tt2294629", ReleaseKey: "frost2013english1080p", ReleaseTitle: "Frost.2013.ENGLISH.1080p",
		Reason: "Fejlrapport: Mangler dansk tale", ScopeKind: "movie", ScopeIMDb: "tt2294629", ScopeTitle: "Frost",
	}, now); err != nil {
		t.Fatal(err)
	}
	bans, err = store.ReleaseBans(ctx)
	if err != nil || len(bans) != 2 {
		t.Fatalf("bans after scoped add = %+v, %v", bans, err)
	}
	if err := store.RemoveReleaseBan(ctx, "frost2013english1080p|movie:tt2294629"); err != nil {
		t.Fatal(err)
	}
	bans, err = store.ReleaseBans(ctx)
	if err != nil || len(bans) != 1 || bans[0].TitleKey != "frost2013english1080p" {
		t.Fatalf("bans after scoped remove = %+v, %v", bans, err)
	}

	// A release that did not start is skipped for one title and can be lifted.
	if err := store.AddReleaseFailure(ctx, streamingstore.ReleaseFailure{
		ScopeKey: "movie:tt2294629", ReleaseKey: "frost2013english1080p", ReleaseTitle: "Frost.2013.ENGLISH.1080p",
		ScopeKind: "movie", ScopeIMDb: "tt2294629", ScopeTitle: "Frost", Reason: "Fejlrapport: Starter ikke",
		RecordedAt: now, ExpiresAt: now.Add(7 * 24 * time.Hour),
	}, now); err != nil {
		t.Fatal(err)
	}
	failures, err := store.ReleaseFailures(ctx, now.Add(time.Hour))
	if err != nil || len(failures) != 1 || failures[0].ReleaseKey != "frost2013english1080p" {
		t.Fatalf("failures = %+v, %v", failures, err)
	}
	if expired, err := store.ReleaseFailures(ctx, now.Add(8*24*time.Hour)); err != nil || len(expired) != 0 {
		t.Fatalf("expired failures = %+v, %v", expired, err)
	}
	if err := store.RemoveReleaseFailure(ctx, "movie:tt2294629", "frost2013english1080p"); err != nil {
		t.Fatal(err)
	}
}
