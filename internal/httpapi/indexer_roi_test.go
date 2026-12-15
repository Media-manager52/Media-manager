package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

// TestStreamingIndexerROIEndpoint proves the owner route is mounted, reads
// only, and returns the 30-day return per indexer including the plain verdict.
func TestStreamingIndexerROIEndpoint(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	indexer, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "newznab", Name: "ROI Indexer", Enabled: true, SecretRef: "ROI_KEY", Config: json.RawMessage(`{"base_url":"https://roi.invalid/api","query_limit":25,"grab_limit":5,"budget_window_seconds":86400,"mode_verified":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReserveIndexerRequest(ctx, indexer.ID.String(), "query", 25, 24*time.Hour, now); err != nil {
		t.Fatal(err)
	}
	ended := now.Add(-10 * time.Minute)
	if err := store.UpsertStreamingPlaybackHistory(ctx, postgres.PlaybackHistoryRecord{
		ID: uuid.NewV7(), SessionKey: "main|Seer|usenet/roi", Viewer: "Seer", Profile: "main", Kind: "movie",
		Title: "ROI Film", Release: "ROI.Film.2020.1080p", Source: "Usenet", Indexer: "ROI Indexer",
		SizeBytes: 100, PositionBytes: 95, BytesSent: 100, State: "stopped", StartedAt: now.Add(-30 * time.Minute), LastActivity: ended, EndedAt: &ended,
	}); err != nil {
		t.Fatal(err)
	}
	media, _ := json.Marshal(map[string]any{"version": 1, "audio": []map[string]any{{"language": "da"}}, "subtitles": []any{}})
	hash := sha256.Sum256([]byte("roi-measurement"))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES($1,'roi-1','','ROI.Film.2020.1080p',$2,0,'measured',$3,$4)`, indexer.ID.String(), hash[:], string(media), now); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertStreamReleaseHealth(ctx, postgres.ReleaseHealthRecord{Profile: "main", HealthKey: "roi-dead", Status: "dead", Indexer: "ROI Indexer", ReleaseTitle: "ROI.Dead.2020", RecordedAt: now.Add(-time.Hour), ExpiresAt: now.Add(6 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}

	request, err := http.NewRequest("GET", testServer.URL+"/api/v1/system/streaming/indexer-roi", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+testOwnerToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	var envelope struct {
		Data postgres.IndexerROI `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.WindowDays != postgres.IndexerROIWindowDays || len(envelope.Data.Indexers) != 1 {
		t.Fatalf("roi = %+v", envelope.Data)
	}
	row := envelope.Data.Indexers[0]
	if row.IntegrationID != indexer.ID.String() || row.Name != "ROI Indexer" || row.Verdict != postgres.IndexerROIVerdictGivesLittle ||
		row.Searches30d != 0 || row.FinishedUploads30d != 1 || row.Measured30d != 1 || row.DanishAudio30d != 1 ||
		row.MissingArticles30d != 1 || row.StartFailures30d != 0 || row.APILimit.Used != 1 || row.APILimit.Limit != 25 {
		t.Fatalf("indexer row = %+v", row)
	}
}
