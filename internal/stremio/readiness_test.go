package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestExplainReadinessCoversEveryState(t *testing.T) {
	cases := []struct {
		state    ReadinessState
		sentence string
		severity string
		fallback bool
	}{
		{ReadinessReady, "Klar til afspilning med det samme.", "good", false},
		{ReadinessNotMeasured, "Titlen er ikke målt endnu.", "neutral", false},
		{ReadinessUnknownSpeech, "Det er endnu uafklaret, om der er dansk tale.", "neutral", false},
		{ReadinessNoDanishAudio, "Ingen udgave har dansk tale ifølge målingen.", "warn", false},
		{ReadinessNoDanishSubtitles, "Ingen udgave har danske undertekster ifølge målingen.", "warn", false},
		{ReadinessIndexerLimit, "Indexerens kvote er opbrugt lige nu.", "warn", false},
		{ReadinessReleaseFailed, "Udgivelsen kunne ikke starte.", "bad", false},
		{ReadinessWaitingNightRun, "Venter på nattens kørsel.", "neutral", false},
		{ReadinessShieldPaused, "Afspilningsskjoldet holder klargøringen tilbage, fordi nogen ser noget lige nu.", "info", false},
		{ReadinessState("something_new"), "Klargøres.", "neutral", true},
		{ReadinessState(""), "Klargøres.", "neutral", true},
	}
	for _, tc := range cases {
		got := ExplainReadiness(tc.state)
		if got.Sentence != tc.sentence || got.Severity != tc.severity {
			t.Fatalf("%q -> %+v, want sentence %q severity %q", tc.state, got, tc.sentence, tc.severity)
		}
		if got.Sentence == "" || got.Sentence == string(tc.state) {
			t.Fatalf("%q produced an empty sentence or raw state: %+v", tc.state, got)
		}
		if tc.fallback && got.State != readinessUnknownState {
			t.Fatalf("unknown state %q -> state %q", tc.state, got.State)
		}
		if !tc.fallback && got.State != string(tc.state) {
			t.Fatalf("known state %q -> state %q", tc.state, got.State)
		}
		for _, technical := range []string{"ffprobe", "429", "mutex"} {
			if strings.Contains(strings.ToLower(got.Sentence), technical) {
				t.Fatalf("%q sentence contains technical term %q: %q", tc.state, technical, got.Sentence)
			}
		}
	}
}

func TestReadinessPayloadIncludesExplanationForReadyAndUnreadyTitles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	report := `{"total":2,"covered":1,"missing":1,
		"first_screen":{"films":2,"covered":1},
		"films":[
			{"imdb":"tt-ready","name":"Klar film","outcome":"ready","reason":"Klar dansk udgave"},
			{"imdb":"tt-missing","name":"Manglende film","outcome":"missing","reason":"Ingen af de 4 udgaver tyder på dansk tale (hverken navn eller indexer)"}]}`
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	summary := readPremeasureSummary(path)
	if summary == nil || summary.Covered != 1 || len(summary.MissingTitles) != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	// A ready title has its own explanation in the mapping.
	if got := ExplainReadiness(ReadinessReady); got.Sentence == "" || got.Severity != "good" {
		t.Fatalf("ready explanation = %+v", got)
	}
	payload, err := json.Marshal(StreamingReadiness{Profile: "main", Premeasure: summary})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Premeasure struct {
			MissingTitles []struct {
				Explanation struct {
					State    string `json:"state"`
					Sentence string `json:"sentence"`
					Severity string `json:"severity"`
				} `json:"explanation"`
			} `json:"missing_titles"`
		} `json:"premeasure"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Premeasure.MissingTitles) != 1 {
		t.Fatalf("payload missing titles = %+v", decoded.Premeasure.MissingTitles)
	}
	explanation := decoded.Premeasure.MissingTitles[0].Explanation
	// No upload was measured. A missing hint cannot establish a negative.
	if explanation.State != string(ReadinessUnknownSpeech) || explanation.Sentence != "Det er endnu uafklaret, om der er dansk tale." || explanation.Severity != "neutral" {
		t.Fatalf("payload explanation = %+v", explanation)
	}
	if !strings.Contains(string(payload), `"explanation"`) {
		t.Fatalf("readiness payload has no explanation field: %s", payload)
	}
}

func TestReadinessDistinguishesPoolAndLanguage(t *testing.T) {
	for reason, want := range map[string]ReadinessState{
		titleBudgetUsed: ReadinessWaitingNightRun,
		"Ingen af de 3 udgaver tyder på dansk tale. Udforskningens kvote er brugt.":  ReadinessWaitingNightRun,
		"Alle 2 lovende udgaver prøvet: 1 med uafklaret lydsprog, 1 uden dansk tale": ReadinessUnknownSpeech,
		"Alle 2 lovende udgaver prøvet: 2 uden dansk tale":                           ReadinessNoDanishAudio,
	} {
		if got := missingTitleState(reason); got != want {
			t.Errorf("%s => %v, want %v", reason, got, want)
		}
	}
}
