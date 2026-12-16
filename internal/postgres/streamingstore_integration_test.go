package postgres

import (
	"context"
	"github.com/media-manager/media-manager/internal/catalog"
	"os"
	"testing"
	"time"
	"uuid"
)

// TestStreamingPlaybackAndReleaseHealthStores proves playback history (with
// Stream Doctor telemetry) and per-profile Usenet release health persist in
// PostgreSQL with idempotent legacy imports, merges, renames and TTL pruning.
func TestStreamingPlaybackAndReleaseHealthStores(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	ended1 := now.Add(-2 * time.Hour)
	ttfb1 := int64(1450)
	viewerID := uuid.NewV7().String()
	row1 := PlaybackHistoryRecord{
		ID:           uuid.NewV7(),
		SessionKey:   "main|Mor|usenet/aaaa",
		Viewer:       "Mor",
		Profile:      "main",
		Kind:         "movie",
		Title:        "Druk",
		Year:         2020,
		IMDb:         "tt10288566",
		Release:      "Druk.2020.2160p.WEB-DL-GRP",
		Source:       "Usenet",
		Indexer:      "OldBoys",
		Quality:      "4K",
		SizeBytes:    10 << 30,
		BytesSent:    3 << 30,
		PeakBPS:      42_000_000,
		TTFBMs:       &ttfb1,
		State:        "stopped",
		Device:       "Nuvio",
		Address:      "203.0.113.10",
		StartedAt:    now.Add(-3 * time.Hour),
		LastActivity: ended1,
		EndedAt:      &ended1,
	}
	ended2 := now.Add(-time.Hour)
	rowShared := PlaybackHistoryRecord{
		ID:           uuid.NewV7(),
		SessionKey:   "main||play/file-1",
		Viewer:       "",
		Profile:      "main",
		Kind:         "movie",
		Title:        "Shared Film",
		Source:       "Bibliotek",
		BytesSent:    50 << 20,
		StartedAt:    now.Add(-90 * time.Minute),
		LastActivity: ended2,
		EndedAt:      &ended2,
	}

	imported, ran, err := store.ImportLegacyPlaybackHistory(ctx, []PlaybackHistoryRecord{row1, rowShared}, now)
	if err != nil || !ran || imported != 2 {
		t.Fatalf("first playback import = (%d, %v, %v), want (2, true, nil)", imported, ran, err)
	}
	// Second import is an idempotent no-op.
	if n, ran2, err := store.ImportLegacyPlaybackHistory(ctx, []PlaybackHistoryRecord{row1}, now.Add(time.Minute)); err != nil || ran2 || n != 0 {
		t.Fatalf("second playback import = (%d, %v, %v), want (0, false, nil)", n, ran2, err)
	}

	// Upserting the same ID updates bytes/ended_at while preserving earliest started_at, TTFB and peak_bps.
	laterEnd := now.Add(-15 * time.Minute)
	updatedRow1 := row1
	updatedRow1.BytesSent = 5 << 30
	updatedRow1.PeakBPS = 30_000_000 // lower than existing 42M -> GREATEST keeps 42M
	updatedRow1.TTFBMs = nil         // COALESCE keeps 1450ms
	updatedRow1.StartedAt = now.Add(-2 * time.Hour)
	updatedRow1.LastActivity = laterEnd
	updatedRow1.EndedAt = &laterEnd
	if err := store.UpsertStreamingPlaybackHistory(ctx, updatedRow1); err != nil {
		t.Fatal(err)
	}

	history, err := store.ListStreamingPlaybackHistory(ctx, now.Add(-24*time.Hour), 100)
	if err != nil || len(history) != 2 {
		t.Fatalf("list playback = %d, %v", len(history), err)
	}
	var gotRow1 PlaybackHistoryRecord
	for _, h := range history {
		if h.ID == row1.ID {
			gotRow1 = h
		}
	}
	if gotRow1.BytesSent != 5<<30 || gotRow1.PeakBPS != 42_000_000 || gotRow1.TTFBMs == nil || *gotRow1.TTFBMs != 1450 || gotRow1.Indexer != "OldBoys" || !gotRow1.StartedAt.Equal(row1.StartedAt) {
		t.Fatalf("merged row1 = %+v", gotRow1)
	}

	// Leaving an orphaned legacy row unbound prevents name reuse.
	if gotRow1.ViewerID != "" {
		t.Fatal("orphan acquired viewer")
	}
	personal := row1
	personal.ID = uuid.NewV7()
	personal.ViewerID = viewerID
	if err := store.UpsertStreamingPlaybackHistory(ctx, personal); err != nil {
		t.Fatal(err)
	}
	// Rename only one identity, never all rows sharing the display name.
	renamed, err := store.RenameStreamingPlaybackViewer(ctx, viewerID, "Mamma")
	if err != nil || renamed != 1 {
		t.Fatalf("rename = %d, %v", renamed, err)
	}
	// Clear shared history removes only Viewer == "".
	cleared, err := store.DeleteSharedStreamingPlaybackHistory(ctx)
	if err != nil || cleared != 1 {
		t.Fatalf("clear shared = %d, %v", cleared, err)
	}
	history, err = store.ListStreamingPlaybackHistory(ctx, now.Add(-24*time.Hour), 100)
	if err != nil || len(history) != 2 {
		t.Fatalf("history %v %d", err, len(history))
	}
	for _, h := range history {
		if (h.ID == personal.ID && (h.ViewerID != viewerID || h.Viewer != "Mamma")) || (h.ID == row1.ID && h.Viewer != "Mor") {
			t.Fatalf("after rename+clear = %+v, %v", history, err)
		}
	}

	// Prune drops expired rows cleanly.
	oldEnded := now.Add(-100 * 24 * time.Hour)
	if err := store.UpsertStreamingPlaybackHistory(ctx, PlaybackHistoryRecord{
		ID:           uuid.NewV7(),
		SessionKey:   "main|Mamma|old",
		Viewer:       "Mamma",
		Profile:      "main",
		Title:        "Ancient",
		StartedAt:    oldEnded,
		LastActivity: oldEnded,
		EndedAt:      &oldEnded,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.PruneStreamingPlaybackHistory(ctx, now.Add(-90*24*time.Hour), 2000); err != nil {
		t.Fatal(err)
	}
	history, err = store.ListStreamingPlaybackHistory(ctx, now.Add(-365*24*time.Hour), 100)
	if err != nil || len(history) != 2 || history[0].Title != "Druk" {
		t.Fatalf("after prune = %+v, %v", history, err)
	}

	// Per-profile release health import, TTL pruning, upsert and delete.
	healthLegacy := []ReleaseHealthRecord{
		{Profile: "main", HealthKey: "idx|dead-release|100|grp", Status: "dead", Indexer: "OldBoys", ReleaseTitle: "Dead.Release", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(6 * 24 * time.Hour)},
		{Profile: "main", HealthKey: "idx|expired|100|grp", Status: "blocked", RecordedAt: now.Add(-5 * time.Hour), ExpiresAt: now.Add(-time.Hour)},
	}
	hImported, hRan, err := store.ImportLegacyReleaseHealth(ctx, "main", healthLegacy, now)
	if err != nil || !hRan || hImported != 1 {
		t.Fatalf("health import = (%d, %v, %v), want (1, true, nil)", hImported, hRan, err)
	}
	if n, ran2, err := store.ImportLegacyReleaseHealth(ctx, "main", healthLegacy, now.Add(time.Minute)); err != nil || ran2 || n != 0 {
		t.Fatalf("second health import = (%d, %v, %v), want (0, false, nil)", n, ran2, err)
	}
	// Kids profile is independent from main.
	if err := store.UpsertStreamReleaseHealth(ctx, ReleaseHealthRecord{
		Profile:      "kids",
		HealthKey:    "idx|kids-blocked|200|grp",
		Status:       "blocked",
		Indexer:      "NZBgeek",
		ReleaseTitle: "Kids.Blocked",
		RecordedAt:   now,
		ExpiresAt:    now.Add(2 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	mainHealth, err := store.LoadStreamReleaseHealth(ctx, "main", now)
	if err != nil || len(mainHealth) != 1 || mainHealth[0].Status != "dead" {
		t.Fatalf("mainHealth = %+v, %v", mainHealth, err)
	}
	// A transient failure or a later successful probe must not downgrade an
	// unexpired dead decision; dead stays authoritative for its full TTL.
	for _, status := range []string{"blocked", "probed"} {
		if err := store.UpsertStreamReleaseHealth(ctx, ReleaseHealthRecord{
			Profile:    "main",
			HealthKey:  "idx|dead-release|100|grp",
			Status:     status,
			RecordedAt: now.Add(time.Minute),
			ExpiresAt:  now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	mainHealth, err = store.LoadStreamReleaseHealth(ctx, "main", now)
	if err != nil || len(mainHealth) != 1 || mainHealth[0].Status != "dead" {
		t.Fatalf("mainHealth after downgrade attempts = %+v, %v", mainHealth, err)
	}
	kidsHealth, err := store.LoadStreamReleaseHealth(ctx, "kids", now)
	if err != nil || len(kidsHealth) != 1 || kidsHealth[0].Status != "blocked" {
		t.Fatalf("kidsHealth = %+v, %v", kidsHealth, err)
	}
	if err := store.DeleteStreamReleaseHealth(ctx, "main", "idx|dead-release|100|grp"); err != nil {
		t.Fatal(err)
	}
	mainHealth, err = store.LoadStreamReleaseHealth(ctx, "main", now)
	if err != nil || len(mainHealth) != 0 {
		t.Fatalf("mainHealth after delete = %+v, %v", mainHealth, err)
	}
}

func TestListAllMediaForStreamingAndLookupByIMDb(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	mediaID := uuid.NewV7()
	now := time.Now().UTC()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at) VALUES($1,'movie','Druk',2020,1,$2,$2)`, mediaID.String(), now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO external_identities(id,media_id,media_kind,namespace,value,state,source,observed_at) VALUES($1,$2,'movie','imdb','tt10288566','verified','tmdb',$3)`, uuid.NewV7().String(), mediaID.String(), now); err != nil {
		t.Fatal(err)
	}

	all, err := store.ListAllMediaForStreaming(ctx)
	if err != nil || len(all) != 1 || all[0].Title != "Druk" {
		t.Fatalf("ListAllMediaForStreaming = %+v, %v", all, err)
	}
	found, ok, err := store.LookupMediaByIMDb(ctx, catalog.KindMovie, "tt10288566")
	if err != nil || !ok || found.ID != mediaID {
		t.Fatalf("LookupMediaByIMDb = %+v, %v, %v", found, ok, err)
	}
	if _, ok, err := store.LookupMediaByIMDb(ctx, catalog.KindSeries, "tt10288566"); err != nil || ok {
		t.Fatalf("wrong kind matched: ok=%v err=%v", ok, err)
	}
}
