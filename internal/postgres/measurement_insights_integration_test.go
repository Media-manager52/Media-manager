package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
	"uuid"
)

func insertInsightMeasurementTracks(t *testing.T, ctx context.Context, store *Store, integrationID uuid.UUID, guid, title, outcome string, audio, subtitles []map[string]any) {
	t.Helper()
	media, err := json.Marshal(map[string]any{"version": 1, "audio": audio, "subtitles": subtitles})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(guid))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES($1,$2,'',$3,$4,0,$5,$6,now())`, integrationID.String(), guid, title, hash[:], outcome, string(media)); err != nil {
		t.Fatal(err)
	}
}

func insertInsightMeasurement(t *testing.T, ctx context.Context, store *Store, integrationID uuid.UUID, guid, title, outcome string, audio, subtitles []string) {
	t.Helper()
	tracks := func(languages []string) []map[string]any {
		out := make([]map[string]any, 0, len(languages))
		for _, language := range languages {
			out = append(out, map[string]any{"language": language})
		}
		return out
	}
	insertInsightMeasurementTracks(t, ctx, store, integrationID, guid, title, outcome, tracks(audio), tracks(subtitles))
}

// TestMeasurementInsightsCountsIndexersHintsAndGroups proves the insights
// cover only measured rows, classify names in the fixed precedent order,
// match Danish languages case-insensitively, and rank release groups of
// uploads without a Danish hint from their real Danish-audio outcomes.
func TestMeasurementInsightsCountsIndexersHintsAndGroups(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	alpha, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Alpha", Config: json.RawMessage(`{"base_url":"https://alpha.invalid/api"}`), SecretRef: "ALPHA_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	beta, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Beta", Config: json.RawMessage(`{"base_url":"https://beta.invalid/api"}`), SecretRef: "BETA_KEY"})
	if err != nil {
		t.Fatal(err)
	}

	insert := func(guid, title, outcome string, audio, subtitles []string) {
		insertInsightMeasurement(t, ctx, store, alpha.ID, guid, title, outcome, audio, subtitles)
	}
	insert("a1", "Film.A.2020.NORDiC.DANiSH.1080p.WEB-DL-Good", "measured", []string{"DA"}, []string{"dan"})
	insert("a2", "Film.B.2020.DANiSH.MULTi.1080p.WEB-DL-Good", "measured", []string{"en"}, []string{"en"})
	insert("a3", "Film.C.2020.MULTi.1080p.DK.WEB-DL-Good", "measured", []string{"da"}, []string{"en"})
	insert("a4", "Film.D.2020.1080p.DK.WEB-DL-Good", "measured", []string{"en"}, []string{"danish"})
	insert("a5", "Film.E.2020.1080p.WEB-DL-Good", "measured", []string{"da"}, []string{"en"})
	insert("a6", "Film.F.2020.1080p.WEB-DL-Good", "measured", []string{"en"}, []string{"da"})
	insert("a7", "Film.G.2020.1080p.WEB-DL-Good.", "measured", []string{"dan"}, []string{"en"})
	insert("a8", "Film.H.2020.1080p.WEB-DL-Low", "measured", []string{"en"}, []string{"en"})
	insert("a9", "Film.I.2020.1080p.WEB-DL-Low", "measured", []string{"en"}, []string{"en"})
	insert("a10", "Film.J.2020.1080p.WEB-DL-Half", "measured", []string{"da"}, []string{"en"})
	insert("a11", "Film.K.2020.1080p.WEB-DL-Half", "measured", []string{"en"}, []string{"en"})
	insert("a12", "Film.L.2020.1080p.WEB.DL", "measured", []string{"da"}, []string{"da"})
	insert("a13", "Film.M.2020.1080p.WEB-DL-", "measured", []string{"en"}, []string{"en"})
	insert("a14", "Film.Unreadable.2020.NORDiC.1080p", "unreadable", []string{"da"}, []string{"da"})
	insertInsightMeasurement(t, ctx, store, beta.ID, "b1", "Film.N.2020.danish.1080p.WEB-DL-Fine", "measured", []string{"Da"}, []string{"DAN"})
	insertInsightMeasurement(t, ctx, store, beta.ID, "b2", "Film.O.2020.1080p.WEB-DL-grP", "measured", []string{"da"}, []string{"en"})

	insights, err := store.MeasurementInsights(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(insights.Indexers) != 2 || insights.Indexers[0] != (IndexerInsight{IntegrationID: alpha.ID.String(), Name: "Alpha", Measured: 13, DanishAudio: 6, DanishSubtitles: 4}) ||
		insights.Indexers[1] != (IndexerInsight{IntegrationID: beta.ID.String(), Name: "Beta", Measured: 2, DanishAudio: 2, DanishSubtitles: 1}) {
		t.Fatalf("indexers = %+v", insights.Indexers)
	}
	wantHints := []NameHintInsight{
		{Hint: "NORDiC", Measured: 1, DanishAudio: 1, DanishSubtitles: 1},
		{Hint: "DANiSH", Measured: 2, DanishAudio: 1, DanishSubtitles: 1},
		{Hint: "MULTi", Measured: 1, DanishAudio: 1, DanishSubtitles: 0},
		{Hint: "DK", Measured: 1, DanishAudio: 0, DanishSubtitles: 1},
		{Hint: "none", Measured: 10, DanishAudio: 5, DanishSubtitles: 2},
	}
	if !slices.Equal(insights.Hints, wantHints) {
		t.Fatalf("hints = %+v, want %+v", insights.Hints, wantHints)
	}
	wantGroups := []ReleaseGroupInsight{
		{Name: "good", Measured: 3, DanishAudio: 2},
		{Name: "half", Measured: 2, DanishAudio: 1},
		{Name: "low", Measured: 2, DanishAudio: 0},
	}
	if !slices.Equal(insights.Groups, wantGroups) {
		t.Fatalf("groups = %+v, want %+v", insights.Groups, wantGroups)
	}
	lightweight, err := store.ReleaseGroupReliability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(lightweight, insights.ReliabilityGroups) {
		t.Fatalf("lightweight reliability = %+v, want %+v", lightweight, insights.ReliabilityGroups)
	}
}

// TestMeasurementInsightsKeepsIndexersWithTheSameNameApart proves statistics
// belong to one integration connection, not to the display name shared by
// indexers of different kinds.
func TestMeasurementInsightsKeepsIndexersWithTheSameNameApart(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()

	newznab, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Shared name", Config: json.RawMessage(`{"base_url":"https://newznab.invalid/api"}`), SecretRef: "NEWZNAB_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	oldboysID := uuid.NewV7()
	now := time.Now().UTC()
	if _, err := store.Pool.Exec(ctx, `INSERT INTO integration_instances(id,kind,name,enabled,is_default,config,secret_ref,created_at,updated_at)
		VALUES($1,'oldboys','Shared name',true,false,'{}'::jsonb,'', $2,$2)`, oldboysID.String(), now); err != nil {
		t.Fatal(err)
	}
	insertInsightMeasurement(t, ctx, store, newznab.ID, "newznab-1", "Film.One.2020.1080p.WEB-DL-Group", "measured", []string{"da"}, nil)
	insertInsightMeasurement(t, ctx, store, oldboysID, "oldboys-1", "Film.One.2020.1080p.WEB-DL-Group", "measured", []string{"en"}, nil)
	insertInsightMeasurement(t, ctx, store, oldboysID, "oldboys-2", "Film.Two.2020.1080p.WEB-DL-Group", "measured", []string{"da"}, nil)

	insights, err := store.MeasurementInsights(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(insights.Indexers) != 2 {
		t.Fatalf("indexers = %+v, want two separate integrations", insights.Indexers)
	}
	byID := make(map[string]IndexerInsight, len(insights.Indexers))
	for _, insight := range insights.Indexers {
		byID[insight.IntegrationID] = insight
		if insight.Name != "Shared name" {
			t.Fatalf("name = %q, want Shared name", insight.Name)
		}
	}
	wantNewznab := IndexerInsight{IntegrationID: newznab.ID.String(), Name: "Shared name", Measured: 1, DanishAudio: 1}
	wantOldboys := IndexerInsight{IntegrationID: oldboysID.String(), Name: "Shared name", Measured: 2, DanishAudio: 1}
	if byID[newznab.ID.String()] != wantNewznab || byID[oldboysID.String()] != wantOldboys {
		t.Fatalf("indexers by id = %+v, want newznab=%+v oldboys=%+v", byID, wantNewznab, wantOldboys)
	}
}

// TestMeasurementInsightsIgnoresNonProgrammeDanishTracks proves commentary and
// audio-description tracks, subtitle sidecars and forced subtitles do not count
// as the programme's Danish audio or full Danish subtitles.
func TestMeasurementInsightsIgnoresNonProgrammeDanishTracks(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	indexer, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Indexer", Config: json.RawMessage(`{"base_url":"https://indexer.invalid/api"}`), SecretRef: "INDEXER_KEY"})
	if err != nil {
		t.Fatal(err)
	}

	insertInsightMeasurementTracks(t, ctx, store, indexer.ID, "extra-1", "Film.A.2020.1080p.WEB-DL-Fake", "measured",
		[]map[string]any{{"language": "en"}, {"language": "da", "extra": true}},
		[]map[string]any{{"language": "da", "external": true}})
	insertInsightMeasurementTracks(t, ctx, store, indexer.ID, "extra-2", "Film.B.2020.1080p.WEB-DL-Fake", "measured",
		[]map[string]any{{"language": "en"}, {"language": "da", "extra": true}},
		[]map[string]any{{"language": "da", "forced": true}})
	for i, guid := range []string{"real-1", "real-2"} {
		insertInsightMeasurementTracks(t, ctx, store, indexer.ID, guid, fmt.Sprintf("Film.%c.2020.1080p.WEB-DL-Real", 'C'+i), "measured",
			[]map[string]any{{"language": "da", "extra": false}},
			[]map[string]any{{"language": "da", "external": false, "forced": false}})
	}

	insights, err := store.MeasurementInsights(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantIndexer := IndexerInsight{IntegrationID: indexer.ID.String(), Name: "Indexer", Measured: 4, DanishAudio: 2, DanishSubtitles: 2}
	if len(insights.Indexers) != 1 || insights.Indexers[0] != wantIndexer {
		t.Fatalf("indexers = %+v, want %+v", insights.Indexers, wantIndexer)
	}
	wantGroups := []ReleaseGroupInsight{
		{Name: "real", Measured: 2, DanishAudio: 2},
		{Name: "fake", Measured: 2, DanishAudio: 0},
	}
	if !slices.Equal(insights.Groups, wantGroups) {
		t.Fatalf("groups = %+v, want %+v", insights.Groups, wantGroups)
	}
	lightweight, err := store.ReleaseGroupReliability(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(lightweight, insights.ReliabilityGroups) {
		t.Fatalf("lightweight reliability = %+v, want %+v", lightweight, insights.ReliabilityGroups)
	}
}

// TestMeasurementInsightsReturnsBestThirtyGroups proves groups need at least
// two measurements, are sorted by Danish-audio rate then count, and stop at
// thirty.
func TestMeasurementInsightsReturnsBestThirtyGroups(t *testing.T) {
	databaseURL := os.Getenv("MEDIA_MANAGER_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("MEDIA_MANAGER_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := subtitleIntegrationStore(t, ctx, databaseURL)
	defer store.Close()
	indexer, err := store.CreateIntegration(ctx, Integration{Kind: "newznab", Name: "Indexer", Config: json.RawMessage(`{"base_url":"https://indexer.invalid/api"}`), SecretRef: "INDEXER_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	insert := func(guid, title string, audio []string) {
		insertInsightMeasurement(t, ctx, store, indexer.ID, guid, title, "measured", audio, nil)
	}
	insert("solo", "Film.2020.1080p.WEB-DL-Solo", []string{"da"})
	for i := 0; i < 4; i++ {
		audio := []string{"en"}
		if i < 3 {
			audio = []string{"da"}
		}
		insert(fmt.Sprintf("best-%d", i), "Film.2020.1080p.WEB-DL-Best", audio)
		insert(fmt.Sprintf("big1-%d", i), "Film.2020.1080p.WEB-DL-Big1", audio)
		insert(fmt.Sprintf("big2-%d", i), "Film.2020.1080p.WEB-DL-Big2", audio)
	}
	for group := 0; group < 32; group++ {
		for part := 0; part < 2; part++ {
			audio := []string{"en"}
			if part == 0 {
				audio = []string{"da"}
			}
			insert(fmt.Sprintf("g%02d-%d", group, part), fmt.Sprintf("Film.2020.1080p.WEB-DL-G%02d", group), audio)
		}
	}
	insights, err := store.MeasurementInsights(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(insights.Groups) != 30 {
		t.Fatalf("groups = %d, want 30", len(insights.Groups))
	}
	want := []ReleaseGroupInsight{
		{Name: "best", Measured: 4, DanishAudio: 3},
		{Name: "big1", Measured: 4, DanishAudio: 3},
		{Name: "big2", Measured: 4, DanishAudio: 3},
	}
	if !slices.Equal(insights.Groups[:3], want) {
		t.Fatalf("first groups = %+v, want %+v", insights.Groups[:3], want)
	}
	if insights.Groups[29].Name != "g26" || insights.Groups[29].Measured != 2 || insights.Groups[29].DanishAudio != 1 {
		t.Fatalf("last group = %+v, want g26", insights.Groups[29])
	}
	for _, group := range insights.Groups {
		if group.Name == "solo" {
			t.Fatal("a group with one measurement was returned")
		}
	}
}
