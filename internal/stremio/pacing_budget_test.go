package stremio

import (
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A grab reservation stops at the viewers' reserve and leaves the budget
// untouched when it is refused.
func TestTakeGrabRespectsViewerReserveWithoutConsumingOnRefusal(t *testing.T) {
	busy := func(remaining int, blocked bool) *indexerBudget {
		return &indexerBudget{Indexer: "Busy", Enabled: true, Grabs: budgetCount{Limit: 100, Remaining: remaining, Blocked: blocked}}
	}
	for _, test := range []struct {
		name          string
		indexer       string
		budget        *indexerBudget
		wantAllowed   bool
		wantRemaining int
	}{
		{name: "above reserve takes one grab", indexer: "Busy", budget: busy(26, false), wantAllowed: true, wantRemaining: 25},
		{name: "at reserve refuses", indexer: "Busy", budget: busy(25, false), wantAllowed: false, wantRemaining: 25},
		{name: "below reserve refuses", indexer: "Busy", budget: busy(10, false), wantAllowed: false, wantRemaining: 10},
		{name: "blocked refuses", indexer: "Busy", budget: busy(90, true), wantAllowed: false, wantRemaining: 90},
		{name: "unknown indexer is allowed", indexer: "Unknown", budget: nil, wantAllowed: true},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			u := &usenetService{}
			u.reserve.budgets = map[string]indexerBudget{}
			if test.budget != nil {
				u.reserve.budgets[test.indexer] = *test.budget
			}
			if got := u.takeGrab(test.indexer); got != test.wantAllowed {
				t.Fatalf("takeGrab(%s)=%v want %v", test.indexer, got, test.wantAllowed)
			}
			if test.budget == nil {
				if len(u.reserve.budgets) != 0 {
					t.Fatalf("unknown indexer created budget state: %v", u.reserve.budgets)
				}
				return
			}
			budget, ok := u.reserve.budgets[test.indexer]
			if !ok || budget.Grabs.Remaining != test.wantRemaining {
				t.Fatalf("budget after takeGrab = %+v, want remaining %d", budget.Grabs, test.wantRemaining)
			}
		})
	}
}

// Concurrent grab reservations never take from the viewers' reserve, and the
// shared percentile helper reports the observed contention latency.
func TestConcurrentTakeGrabNeverCrossesViewerReserve(t *testing.T) {
	const callers = 128
	const wantRemaining = 25 // 1/4 of the limit of 100 stays for viewers
	u := &usenetService{}
	u.reserve.budgets = map[string]indexerBudget{
		"Busy": {Indexer: "Busy", Enabled: true, Grabs: budgetCount{Limit: 100, Remaining: 60}, Queries: budgetCount{Limit: 1000, Remaining: 900}},
	}
	latencies := make([]time.Duration, callers)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			began := time.Now()
			if u.takeGrab("Busy") {
				allowed.Add(1)
			}
			latencies[i] = time.Since(began)
		}(i)
	}
	close(start)
	wg.Wait()
	wantAllowed := 60 - wantRemaining
	if got := int(allowed.Load()); got != wantAllowed {
		t.Fatalf("takeGrab allowed=%d want %d", got, wantAllowed)
	}
	budget := u.reserve.budgets["Busy"]
	if budget.Grabs.Remaining != wantRemaining {
		t.Fatalf("remaining grabs=%d want reserve %d", budget.Grabs.Remaining, wantRemaining)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	t.Logf("concurrent takeGrab: callers=%d p50=%s p95=%s", callers,
		addonLoadPercentile(latencies, 0.50), addonLoadPercentile(latencies, 0.95))
}
