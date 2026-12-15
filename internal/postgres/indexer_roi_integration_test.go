package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/indexers"
)

func insertROIMeasurement(t *testing.T, ctx context.Context, store *Store, integrationID uuid.UUID, guid, title string, measuredAt time.Time, audio, subtitles []map[string]any) {
	t.Helper()
	media, err := json.Marshal(map[string]any{"version": 1, "audio": audio, "subtitles": subtitles})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(guid))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES($1,$2,'',$3,$4,0,'measured',$5,$6)`, integrationID.String(), guid, title, hash[:], string(media), measuredAt.UTC()); err != nil {
		t.Fatal(err)
	}
}

func insertROIPlayback(t *testing.T, ctx context.Context, store *Store, indexer, release string, startedAt time.Time, size, position int64, failureCode string) {
	t.Helper()
	ended := startedAt.Add(20 * time.Minute)
	if err := store.UpsertStreamingPlaybackHistory(ctx, PlaybackHistoryRecord{
		ID: uuid.NewV7(), SessionKey: "main|Seer|" + release, Viewer: "Seer", Profile: "main",
		Kind: "movie", Title: "Film", Release: release, Source: "Usenet", Indexer: indexer,
		SizeBytes: size, PositionBytes: position, BytesSent: size, State: "stopped", FailureCode: failureCode,
		StartedAt: startedAt, LastActivity: ended, EndedAt: &ended,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestIndexerROICountsReturnAndFailuresPerIndexer proves the 30-day window,
// that distinct finished uploads drive the verdict, that planned and old
// searches are ignored, that only programme Danish audio counts, that failed
// sessions and old rows do not count, and that release failures are attributed
// to the indexer that recorded them.
func TestIndexerROICountsReturnAndFailuresPerIndexer(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	big, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Big Indexer", Enabled: true, SecretRef: "BIG_KEY", Config: json.RawMessage(`{"base_url":"https://big.invalid/api","query_limit":100,"grab_limit":10,"budget_window_seconds":86400,"mode_verified":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	little, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Little Indexer", Enabled: true, SecretRef: "LITTLE_KEY", Config: json.RawMessage(`{"base_url":"https://little.invalid/api","query_limit":50,"grab_limit":10,"budget_window_seconds":86400,"mode_verified":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	idle, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Idle Indexer", Enabled: true, SecretRef: "IDLE_KEY", Config: json.RawMessage(`{"base_url":"https://idle.invalid/api","query_limit":20,"grab_limit":10,"budget_window_seconds":86400,"mode_verified":true}`)})
	if err != nil {
		t.Fatal(err)
	}

	// Two queries reserved now for Big; Little has a stated indexer counter.
	for range 2 {
		if retry, err := store.ReserveIndexerRequest(ctx, big.ID.String(), "query", 100, 24*time.Hour, now); err != nil || !retry.IsZero() {
			t.Fatalf("reserve query = (%v, %v)", retry, err)
		}
	}
	if err := store.SaveProviderLimits(ctx, little.ID.String(), indexers.ProviderLimits{ObservedAt: now, QueryUsed: 7, QueryMax: 50, GrabUsed: -1, GrabMax: -1}); err != nil {
		t.Fatal(err)
	}

	// Searches: Big has one answered and one failed search, while a deferred
	// entry, a planned entry and a search outside the 30-day window do not
	// count. Little has one answered search.
	mediaID, rootID, profileID, workflowID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO library_roots(id,media_kind,name,destination_root,plex_visible_root,source_visible_root,is_default,enabled) VALUES($1,'movie','ROI Movies','/library','/library','/output',true,true)`, rootID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO quality_profiles(id,media_kind,name,policy_version,policy,upgrades_enabled,is_default,enabled) VALUES($1,'movie','ROI Profile',1,'{}',true,true,true)`, profileID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at) VALUES($1,'movie','ROI Movie',2026,1,$2,$2)`, mediaID.String(), now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO workflows(id,media_id,state,root_id,quality_profile_id,variant,revision,created_at,updated_at) VALUES($1,$2,'searching',$3,$4,'default',1,$5,$5)`, workflowID.String(), mediaID.String(), rootID.String(), profileID.String(), now); err != nil {
		t.Fatal(err)
	}
	insertRun := func(startedAt time.Time, outcomes map[uuid.UUID]string) {
		runID := uuid.NewV7()
		if _, err := store.Pool.Exec(ctx, `INSERT INTO search_runs(id,workflow_id,mode,query_fingerprint,state,policy_version,started_at,completed_at) VALUES($1,$2,'targeted',$3,'complete',1,$4,$4)`, runID.String(), workflowID.String(), []byte(startedAt.Format("150405")), startedAt); err != nil {
			t.Fatal(err)
		}
		for id, state := range outcomes {
			if _, err := store.Pool.Exec(ctx, `INSERT INTO search_run_indexers(search_run_id,indexer_instance_id,state,completed_at) VALUES($1,$2,$3,$4)`, runID.String(), id.String(), state, startedAt); err != nil {
				t.Fatal(err)
			}
		}
	}
	insertRun(now.Add(-24*time.Hour), map[uuid.UUID]string{big.ID: "succeeded", little.ID: "succeeded"})
	insertRun(now.Add(-23*time.Hour), map[uuid.UUID]string{big.ID: "failed"})
	insertRun(now.Add(-22*time.Hour), map[uuid.UUID]string{big.ID: "planned"})
	insertRun(now.Add(-22*time.Hour), map[uuid.UUID]string{big.ID: "deferred"})
	insertRun(now.Add(-31*24*time.Hour), map[uuid.UUID]string{big.ID: "succeeded"})

	// Playback: Big has three distinct uploads played to the end (one twice),
	// an unfinished upload, a failed session that reached the end, and one old
	// finished upload; Little has one finished upload.
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.A.2020", now.Add(-5*time.Hour), 1000, 950, "")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.A.2020", now.Add(-4*time.Hour), 1000, 990, "")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.B.2020", now.Add(-3*time.Hour), 1000, 900, "")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.C.2020", now.Add(-2*time.Hour), 1000, 950, "")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.D.2020", now.Add(-2*time.Hour), 1000, 500, "")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.E.2020", now.Add(-2*time.Hour), 1000, 990, "terminated_by_admin")
	insertROIPlayback(t, ctx, store, "Big Indexer", "Film.Old.2020", now.Add(-40*24*time.Hour), 1000, 950, "")
	insertROIPlayback(t, ctx, store, "Little Indexer", "Film.L.2020", now.Add(-2*time.Hour), 1000, 950, "")

	// Measurements: Big has two measured uploads with Danish programme audio
	// (one with only a commentary Danish track), one measured without Danish,
	// one unreadable and one older than the window. Little has one.
	insertROIMeasurement(t, ctx, store, big.ID, "big-da", "Big.DA.2020", now.Add(-time.Hour),
		[]map[string]any{{"language": "en"}, {"language": "da"}}, nil)
	insertROIMeasurement(t, ctx, store, big.ID, "big-extra", "Big.Extra.2020", now.Add(-2*time.Hour),
		[]map[string]any{{"language": "en"}, {"language": "da", "extra": true}}, nil)
	insertROIMeasurement(t, ctx, store, big.ID, "big-en", "Big.EN.2020", now.Add(-3*time.Hour),
		[]map[string]any{{"language": "en"}}, nil)
	insertROIMeasurement(t, ctx, store, big.ID, "big-old", "Big.Old.2020", now.Add(-40*24*time.Hour),
		[]map[string]any{{"language": "da"}}, nil)
	unreadableHash := sha256.Sum256([]byte("big-unreadable"))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES($1,'big-unreadable','','Big.Unreadable', $2,0,'unreadable','{"audio":[{"language":"da"}]}',$3)`, big.ID.String(), unreadableHash[:], now); err != nil {
		t.Fatal(err)
	}
	insertROIMeasurement(t, ctx, store, little.ID, "little-da", "Little.DA.2020", now.Add(-time.Hour),
		[]map[string]any{{"language": "da"}}, nil)

	// Release health: missing articles (dead) and start failures (blocked).
	for _, rec := range []ReleaseHealthRecord{
		{Profile: "main", HealthKey: "big-dead-1", Status: "dead", Indexer: "Big Indexer", ReleaseTitle: "Dead.One", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour)},
		{Profile: "kids", HealthKey: "big-dead-1", Status: "dead", Indexer: "Big Indexer", ReleaseTitle: "Dead.One", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour)},
		{Profile: "main", HealthKey: "big-dead-2", Status: "dead", Indexer: "Big Indexer", ReleaseTitle: "Dead.Two", RecordedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour)},
		{Profile: "main", HealthKey: "big-blocked", Status: "blocked", Indexer: "Big Indexer", ReleaseTitle: "Blocked.One", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(2 * time.Hour)},
		{Profile: "main", HealthKey: "big-old-dead", Status: "dead", Indexer: "Big Indexer", ReleaseTitle: "Dead.Old", RecordedAt: now.Add(-40 * 24 * time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour)},
		{Profile: "main", HealthKey: "little-blocked", Status: "blocked", Indexer: "Little Indexer", ReleaseTitle: "Blocked.Little", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(2 * time.Hour)},
	} {
		if err := store.UpsertStreamReleaseHealth(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	// A later successful prepare overwrites big-dead-1 with probed (and clears
	// the kids copy), a successful probe deletes big-dead-2, and loading after
	// a restart prunes the expired cache rows. The failures recorded in the
	// window must still count from the durable failure history.
	if err := store.UpsertStreamReleaseHealth(ctx, ReleaseHealthRecord{
		Profile: "main", HealthKey: "big-dead-1", Status: "probed",
		RecordedAt: now, ExpiresAt: now.Add(6 * 24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteStreamReleaseHealth(ctx, "kids", "big-dead-1"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteStreamReleaseHealth(ctx, "main", "big-dead-2"); err != nil {
		t.Fatal(err)
	}
	if remaining, err := store.LoadStreamReleaseHealth(ctx, "main", now.Add(8*24*time.Hour)); err != nil || len(remaining) != 0 {
		t.Fatalf("pruned main health = %+v, %v, want no current rows", remaining, err)
	}

	roi, err := store.IndexerROI(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if roi.WindowDays != IndexerROIWindowDays || len(roi.Indexers) != 3 {
		t.Fatalf("roi = %+v, want 3 indexers over %d days", roi, IndexerROIWindowDays)
	}
	byName := map[string]IndexerROIRow{}
	for _, row := range roi.Indexers {
		byName[row.Name] = row
	}
	gotBig := byName["Big Indexer"]
	if gotBig.Verdict != IndexerROIVerdictGivesMuch || gotBig.Searches30d != 2 || gotBig.FinishedUploads30d != 3 ||
		gotBig.Measured30d != 3 || gotBig.DanishAudio30d != 1 || gotBig.MissingArticles30d != 2 || gotBig.StartFailures30d != 1 ||
		gotBig.APILimit.Used != 2 || gotBig.APILimit.Limit != 100 || gotBig.APILimit.WindowSeconds != 86400 || gotBig.APILimit.FromIndexer ||
		gotBig.AmbiguousName {
		t.Fatalf("Big Indexer = %+v", gotBig)
	}
	gotLittle := byName["Little Indexer"]
	if gotLittle.Verdict != IndexerROIVerdictGivesLittle || gotLittle.Searches30d != 1 || gotLittle.FinishedUploads30d != 1 ||
		gotLittle.Measured30d != 1 || gotLittle.DanishAudio30d != 1 || gotLittle.MissingArticles30d != 0 || gotLittle.StartFailures30d != 1 ||
		gotLittle.APILimit.Used != 7 || gotLittle.APILimit.Limit != 50 || !gotLittle.APILimit.FromIndexer {
		t.Fatalf("Little Indexer = %+v", gotLittle)
	}
	if gotIdle := byName["Idle Indexer"]; gotIdle.IntegrationID != idle.ID.String() || gotIdle.Verdict != IndexerROIVerdictNoData || gotIdle.Searches30d != 0 || gotIdle.APILimit.Limit != 20 || gotIdle.APILimit.Used != 0 {
		t.Fatalf("Idle Indexer = %+v", gotIdle)
	}
	if roi.Indexers[0].Name != "Big Indexer" || roi.Indexers[1].Name != "Little Indexer" || roi.Indexers[2].Name != "Idle Indexer" {
		t.Fatalf("order = %+v, want best return first", roi.Indexers)
	}
}

// TestIndexerROIDoesNotDoubleCountSharedNames proves playbacks recorded under
// a display name shared by two integrations are not attributed to either.
func TestIndexerROIDoesNotDoubleCountSharedNames(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	now := time.Now().UTC().Truncate(time.Microsecond)
	first, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Shared Name", Enabled: true, SecretRef: "SHARED_A", Config: json.RawMessage(`{"base_url":"https://a.invalid/api","query_limit":10,"grab_limit":10,"budget_window_seconds":86400}`)})
	if err != nil {
		t.Fatal(err)
	}
	secondID := uuid.NewV7()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO integration_instances(id,kind,name,enabled,is_default,config,secret_ref,created_at,updated_at)
		VALUES($1,'oldboys','Shared Name',true,false,'{}'::jsonb,'', $2,$2)`, secondID.String(), now); err != nil {
		t.Fatal(err)
	}
	unique, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Unique Name", Enabled: true, SecretRef: "UNIQUE_KEY", Config: json.RawMessage(`{"base_url":"https://unique.invalid/api","query_limit":10,"grab_limit":10,"budget_window_seconds":86400}`)})
	if err != nil {
		t.Fatal(err)
	}
	insertROIPlayback(t, ctx, store, "Shared Name", "Film.Shared.2020", now.Add(-time.Hour), 1000, 990, "")
	if err := store.UpsertStreamReleaseHealth(ctx, ReleaseHealthRecord{Profile: "main", HealthKey: "shared-dead", Status: "dead", Indexer: "Shared Name", ReleaseTitle: "Shared", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(7 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}

	roi, err := store.IndexerROI(ctx, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	sharedRows := 0
	for _, row := range roi.Indexers {
		switch row.IntegrationID {
		case first.ID.String(), secondID.String():
			sharedRows++
			if !row.AmbiguousName {
				t.Fatalf("shared-name indexer %s did not flag ambiguous attribution: %+v", row.Name, row)
			}
			if row.FinishedUploads30d != 0 || row.MissingArticles30d != 0 {
				t.Fatalf("shared-name indexer %s counted name-only evidence: %+v", row.Name, row)
			}
			if row.Verdict != IndexerROIVerdictNoData {
				t.Fatalf("shared-name indexer %s verdict = %q, want %q", row.Name, row.Verdict, IndexerROIVerdictNoData)
			}
		case unique.ID.String():
			if row.AmbiguousName {
				t.Fatalf("unique-name indexer was flagged ambiguous: %+v", row)
			}
		}
	}
	if sharedRows != 2 {
		t.Fatalf("shared-name rows = %d, want 2", sharedRows)
	}
}
