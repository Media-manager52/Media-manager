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

func insertInsightMeasurement(t *testing.T, ctx context.Context, store *Store, integrationID uuid.UUID, guid, title, outcome string, audio, subtitles []string) {
	t.Helper()
	tracks := func(languages []string) []map[string]string {
		out := make([]map[string]string, 0, len(languages))
		for _, language := range languages {
			out = append(out, map[string]string{"language": language})
		}
		return out
	}
	media, err := json.Marshal(map[string]any{"version": 1, "audio": tracks(audio), "subtitles": tracks(subtitles)})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(guid))
	if _, err := store.Pool.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES($1,$2,'',$3,$4,0,$5,$6,now())`, integrationID.String(), guid, title, hash[:], outcome, string(media)); err != nil {
		t.Fatal(err)
	}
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
	if len(insights.Indexers) != 2 || insights.Indexers[0] != (IndexerInsight{Name: "Alpha", Measured: 13, DanishAudio: 6, DanishSubtitles: 4}) ||
		insights.Indexers[1] != (IndexerInsight{Name: "Beta", Measured: 2, DanishAudio: 2, DanishSubtitles: 1}) {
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
