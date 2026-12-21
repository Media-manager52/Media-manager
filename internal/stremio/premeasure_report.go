package stremio

import (
	"time"
)

// premeasureReport is one run's result, saved as premeasure/report.json in
// the profile's state folder while the run goes on (and one line in
// history.jsonl when it ends).
type premeasureReport struct {
	Started  time.Time          `json:"started"`
	Finished time.Time          `json:"finished,omitzero"`
	Running  bool               `json:"running"`
	Catalog  bool               `json:"catalog"`
	Rows     []string           `json:"rows"`
	Depth    int                `json:"depth"`
	Total    int                `json:"total"`
	Done     int                `json:"done"`
	Films    []premeasureResult `json:"films"`
	// Covered counts films with a ready Danish choice (library, ready
	// before, covered in this run); FirstScreen the same for the first
	// screen.
	Covered        int               `json:"covered"`
	CoveredThisRun int               `json:"covered_this_run"`
	Missing        int               `json:"missing"`
	FirstScreen    premeasureCount   `json:"first_screen"`
	Personal       premeasureCount   `json:"personal"`
	MeasureSet     premeasureMeasure `json:"measure_set"`
	// Preparations are the uploads tried in this run, also those that
	// failed: each is at most one grab (none when Media Manager's NZB cache
	// already holds it, or when the indexer refused it).
	Preparations          int               `json:"preparations"`
	PreparationsByIndexer map[string]int    `json:"preparations_by_indexer"`
	FirstLists            firstListsSummary `json:"first_lists_last_24h"`
}

type premeasureCount struct {
	Films   int `json:"films"`
	Covered int `json:"covered"`
}

// premeasureMeasure compares the measure set now with before the first run.
type premeasureMeasure struct {
	Since         time.Time `json:"since,omitzero"`
	Films         int       `json:"films"`
	CoveredBefore int       `json:"covered_before"`
	CoveredNow    int       `json:"covered_now"`
}

type premeasureResult struct {
	IMDb    string   `json:"imdb"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind,omitempty"`
	Places  []string `json:"places"`
	Phase   int      `json:"phase"`
	Season  int      `json:"season,omitempty"`
	Episode int      `json:"episode,omitempty"`
	Outcome string   `json:"outcome"`
	Reason  string   `json:"reason"`
	Release string   `json:"release,omitempty"`
	Limited bool     `json:"limited,omitempty"`
	// Checked is when an earlier run checked a film this run skipped.
	Checked  time.Time           `json:"checked,omitzero"`
	Attempts []premeasureAttempt `json:"attempts,omitempty"`
}

type premeasureAttempt struct {
	Comparison  *selectionComparison `json:"comparison,omitempty"`
	Grab        bool                 `json:"grab,omitempty"`
	UnknownCost bool                 `json:"unknown_cost,omitempty"`
	Forecast    *streamForecast      `json:"forecast,omitempty"`
	Release     string               `json:"release"`
	Indexer     string               `json:"indexer"`
	Result      string               `json:"result"`
	Audio       []string             `json:"audio,omitempty"`
	// Explored marks an upload measured although its name gave no hint of
	// Danish speech (premeasure_explore.go).
	Explored bool `json:"explored,omitempty"`
	aborted  bool
}

func coveredOutcome(outcome string) bool {
	return outcome == premeasureLibrary || outcome == premeasureReady || outcome == premeasureCovered
}
