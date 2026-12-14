package stremio

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPremeasureSummaryGroupsMissingReasons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, []byte(`{"started":"2026-12-14T02:00:00Z","finished":"2026-12-14T02:30:00Z","total":5,"covered":2,"missing":3,"covered_this_run":1,
		"first_screen":{"films":4,"covered":2},
		"films":[
		{"imdb":"tt1","name":"A","outcome":"ready","reason":"Klar dansk udgave"},
		{"imdb":"tt2","name":"B","outcome":"library","reason":"Biblioteksfil med dansk tale"},
		{"imdb":"tt3","name":"C","outcome":"missing","reason":"Ingen af de 4 udgaver tyder på dansk tale (hverken navn eller indexer)"},
		{"imdb":"tt4","name":"D","outcome":"missing","reason":"Ingen af de 12 udgaver tyder på dansk tale (hverken navn eller indexer)"},
		{"imdb":"tt5","name":"E","outcome":"missing","reason":"Ingen udgaver fundet hos indexerne"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	summary := readPremeasureSummary(path)
	if summary == nil || summary.Total != 5 || summary.FromLibrary != 1 || summary.Finished == nil || summary.FirstScreen.Covered != 2 {
		t.Fatalf("summary = %+v", summary)
	}
	if len(summary.Reasons) != 2 || summary.Reasons[0].Count != 2 || summary.Reasons[0].Reason != "Ingen af de N udgaver tyder på dansk tale (hverken navn eller indexer)" {
		t.Fatalf("reasons = %+v", summary.Reasons)
	}
	if len(summary.MissingTitles) != 3 || summary.MissingTitles[0].Reason == "" {
		t.Fatalf("missing = %+v", summary.MissingTitles)
	}
	if readPremeasureSummary(filepath.Join(t.TempDir(), "none.json")) != nil {
		t.Fatal("missing report gave a summary")
	}
}
