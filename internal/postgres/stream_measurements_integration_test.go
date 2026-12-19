package postgres

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestStreamMeasurementsBelongToOneExactUpload proves a measurement is stored
// and read back only for the exact indexer upload it was taken from, and that
// measuring the upload again replaces it.
func TestStreamMeasurementsBelongToOneExactUpload(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	first, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "First", Config: json.RawMessage(`{"base_url":"https://first.invalid/api"}`), SecretRef: "FIRST_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Second", Config: json.RawMessage(`{"base_url":"https://second.invalid/api"}`), SecretRef: "SECOND_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	measured := StreamMeasurement{IntegrationID: first.ID, NativeGUID: "guid-1", Title: "Example.2020.1080p-GRP", NZBSHA256: [32]byte{1}, FileSize: 42, Outcome: "measured", Media: json.RawMessage(`{"version":1,"audio":[{"language":"da"}]}`), MeasuredAt: now}
	if err := store.SaveStreamMeasurement(ctx, measured); err != nil {
		t.Fatal(err)
	}
	exact := StreamMeasurementKey{IntegrationID: first.ID, NativeGUID: "guid-1"}
	sameNameElsewhere := StreamMeasurementKey{IntegrationID: second.ID, NativeGUID: "guid-1"}
	found, err := store.StreamMeasurements(ctx, []StreamMeasurementKey{exact, sameNameElsewhere, {IntegrationID: first.ID, NativeGUID: "guid-2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("found %d measurements, want only the exact upload's", len(found))
	}
	got := found[exact]
	if got.Outcome != "measured" || got.FileSize != 42 || got.NZBSHA256 != measured.NZBSHA256 || !got.MeasuredAt.Equal(now) || got.Title != measured.Title {
		t.Fatalf("read back %+v", got)
	}
	measured.Outcome, measured.Media, measured.MeasuredAt = "unreadable", json.RawMessage(`{"version":1}`), now.Add(time.Minute)
	if err := store.SaveStreamMeasurement(ctx, measured); err != nil {
		t.Fatal(err)
	}
	found, err = store.StreamMeasurements(ctx, []StreamMeasurementKey{exact})
	if err != nil {
		t.Fatal(err)
	}
	if found[exact].Outcome != "unreadable" {
		t.Fatalf("a new measurement did not replace the old one: %+v", found[exact])
	}
	// Each episode of a season pack is its own file.
	episode := StreamMeasurement{IntegrationID: first.ID, NativeGUID: "pack", Part: "S01E01", Title: "Show.S01.1080p-GRP", Outcome: "measured", Media: json.RawMessage(`{"version":1}`), MeasuredAt: now}
	if err := store.SaveStreamMeasurement(ctx, episode); err != nil {
		t.Fatal(err)
	}
	episode.Part, episode.FileSize = "S01E02", 7
	if err := store.SaveStreamMeasurement(ctx, episode); err != nil {
		t.Fatal(err)
	}
	firstEpisode := StreamMeasurementKey{IntegrationID: first.ID, NativeGUID: "pack", Part: "S01E01"}
	thirdEpisode := StreamMeasurementKey{IntegrationID: first.ID, NativeGUID: "pack", Part: "S01E03"}
	found, err = store.StreamMeasurements(ctx, []StreamMeasurementKey{firstEpisode, thirdEpisode})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[firstEpisode].FileSize != 0 {
		t.Fatalf("season pack episodes mixed up: %+v", found)
	}
	// One measured episode stands for the whole pack upload: the first
	// measured episode, never an unreadable one, never another indexer's.
	unreadable := StreamMeasurement{IntegrationID: first.ID, NativeGUID: "pack", Part: "S01E00", Title: "Show.S01.1080p-GRP", Outcome: "unreadable", Media: json.RawMessage(`{"version":1}`), MeasuredAt: now}
	if err := store.SaveStreamMeasurement(ctx, unreadable); err != nil {
		t.Fatal(err)
	}
	newest := StreamMeasurement{IntegrationID: first.ID, NativeGUID: "pack", Part: "S01E02", Title: "Show.S01.1080p-GRP2", NZBSHA256: [32]byte{2}, Outcome: "measured", Media: json.RawMessage(`{"version":1}`), MeasuredAt: now.Add(time.Second)}
	if err := store.SaveStreamMeasurement(ctx, newest); err != nil {
		t.Fatal(err)
	}
	otherSeason := StreamMeasurementKey{IntegrationID: first.ID, NativeGUID: "pack", Part: "S02E01"}
	uploads, err := store.StreamUploadMeasurements(ctx, []StreamMeasurementKey{thirdEpisode, otherSeason, {IntegrationID: second.ID, NativeGUID: "pack", Part: "S01E03"}, exact})
	if err != nil {
		t.Fatal(err)
	}
	if len(uploads) != 1 || uploads[thirdEpisode].Part != "S01E02" || uploads[thirdEpisode].NZBSHA256 != newest.NZBSHA256 {
		t.Fatalf("upload measurements = %+v, want the same season's newest measured episode only", uploads)
	}
	// Even a second provider listing the same bytes only contributes
	// one observation to the model. The latest known copy wins.
	twin := newest
	twin.IntegrationID = second.ID
	twin.MeasuredAt = now.Add(2 * time.Minute)
	twin.Media = json.RawMessage(`{"version":1,"file":"/private","selection":{"id":"tt0000001","audio":["da"]}}`)
	if err := store.SaveStreamMeasurement(ctx, twin); err != nil {
		t.Fatal(err)
	}
	samples, err := store.RecentStreamSamples(ctx)
	if err != nil {
		t.Fatal(err)
	}
	copies := 0
	for _, sample := range samples {
		if sample.Title != twin.Title {
			continue
		}
		if sample.Indexer != "Second" {
			t.Fatal("duplicate or outdated NZB", sample.Indexer)
		}
		copies++
		var fields map[string]any
		if json.Unmarshal(sample.Media, &fields) != nil || fields["file"] != nil || fields["selection"] == nil {
			t.Fatal("unexpected training fields")
		}
	}
	if copies != 1 {
		t.Fatalf("expected a single new sample, got %v", samples)
	}
	episode.Part = "S1E1"
	if err := store.SaveStreamMeasurement(ctx, episode); err == nil {
		t.Fatal("a malformed episode part was stored")
	}
	if err := store.SaveStreamMeasurement(ctx, StreamMeasurement{IntegrationID: first.ID, NativeGUID: "", Outcome: "measured", Media: json.RawMessage(`{}`), MeasuredAt: now}); err == nil {
		t.Fatal("a measurement without an upload id was stored")
	}
}
