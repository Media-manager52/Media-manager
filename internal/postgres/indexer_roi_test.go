package postgres

import "testing"

func TestIndexerROIVerdictUsesReturnThenActivity(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		row  IndexerROIRow
		want string
	}{
		"three finished uploads gives much": {
			row:  IndexerROIRow{FinishedUploads30d: 3, Searches30d: 40},
			want: IndexerROIVerdictGivesMuch,
		},
		"two finished uploads gives little": {
			row:  IndexerROIRow{FinishedUploads30d: 2, Searches30d: 40},
			want: IndexerROIVerdictGivesLittle,
		},
		"measured danish audio is a little value": {
			row:  IndexerROIRow{DanishAudio30d: 1, Measured30d: 2, Searches30d: 4},
			want: IndexerROIVerdictGivesLittle,
		},
		"searches without return only spend queries": {
			row:  IndexerROIRow{Searches30d: 12},
			want: IndexerROIVerdictOnlyQueries,
		},
		"api use without searches or return only spends queries": {
			row:  IndexerROIRow{APILimit: IndexerROIAPILimit{Used: 4, Limit: 100}},
			want: IndexerROIVerdictOnlyQueries,
		},
		"measurements without danish audio only spend queries": {
			row:  IndexerROIRow{Measured30d: 2, Searches30d: 3},
			want: IndexerROIVerdictOnlyQueries,
		},
		"failures without return only spend queries": {
			row:  IndexerROIRow{MissingArticles30d: 1, StartFailures30d: 2},
			want: IndexerROIVerdictOnlyQueries,
		},
		"nothing recorded has no verdict yet": {
			row:  IndexerROIRow{APILimit: IndexerROIAPILimit{Limit: 100}},
			want: IndexerROIVerdictNoData,
		},
	} {
		if got := indexerROIVerdict(tc.row); got != tc.want {
			t.Errorf("%s: verdict = %q, want %q", name, got, tc.want)
		}
	}
}

func TestIndexerROIVerdictRanksBestReturnFirst(t *testing.T) {
	t.Parallel()
	if indexerROIVerdictRank(IndexerROIVerdictGivesMuch) >= indexerROIVerdictRank(IndexerROIVerdictGivesLittle) ||
		indexerROIVerdictRank(IndexerROIVerdictGivesLittle) >= indexerROIVerdictRank(IndexerROIVerdictOnlyQueries) ||
		indexerROIVerdictRank(IndexerROIVerdictOnlyQueries) >= indexerROIVerdictRank(IndexerROIVerdictNoData) {
		t.Fatal("verdict order must be gives much, gives little, only queries, no data")
	}
}
