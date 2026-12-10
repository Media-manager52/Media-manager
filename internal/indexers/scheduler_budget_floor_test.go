package indexers

import (
	"testing"
	"time"
)

func TestIndexerBudgetPacingFloorPerKind(t *testing.T) {
	for _, test := range []struct {
		kind string
		ms   int64
		want time.Duration
	}{
		{"oldboys", 2000, 2 * time.Second},
		{"oldboys", 500, 2 * time.Second},
		{"oldboys", 5000, 5 * time.Second},
		{"newznab", 2000, 3 * time.Second},
		{"newznab", 0, 3 * time.Second},
	} {
		if got := IndexerBudget(test.kind, test.ms, 0, 0, 0).MinimumInterval; got != test.want {
			t.Errorf("%s %d ms: pacing %s, want %s", test.kind, test.ms, got, test.want)
		}
	}
	if got := NewznabBudget(2000, 0, 0, 0).MinimumInterval; got != 3*time.Second {
		t.Errorf("NewznabBudget kept its 3 s floor: %s", got)
	}
}
