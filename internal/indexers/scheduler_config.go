package indexers

import (
	"context"
	"strings"
	"time"
)

func NewScheduler(globalLimit int, store SnapshotStore) *Scheduler {
	if globalLimit < 1 {
		globalLimit = 1
	}
	return &Scheduler{lanes: make(map[string]*lane), global: make(chan struct{}, globalLimit), browse: make(chan struct{}, BrowseConcurrency), store: store, now: time.Now, wait: waitForPacing}
}

func waitForPacing(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// BrowseConcurrency is how many viewer stream-list requests may be in flight
// across all indexers, separately from the global limit for other work.
const BrowseConcurrency = 16

// slots returns the in-flight pool a workload draws from.
func (scheduler *Scheduler) slots(workload Workload) chan struct{} {
	if workload == WorkloadBrowse && scheduler.browse != nil {
		return scheduler.browse
	}
	return scheduler.global
}

// waitsForPacing reports whether a workload waits for the indexer's next
// pacing slot while holding its lane instead of deferring. Browse does so for
// the viewer; the newest-uploads feed does so because it is one small request
// every few minutes that would otherwise keep losing the slot to the steady
// stream of searches. Pacing and failure cooldowns are honoured unchanged.
func waitsForPacing(workload Workload) bool {
	return workload == WorkloadBrowse || workload == WorkloadFeed
}

// Maximum time a viewer-facing browse request may hold an indexer lane while
// waiting for its next permitted pacing slot. Longer waits are caused by a
// failure cooldown, which is reported rather than held.
const maxBrowsePacingWait = 10 * time.Second

// ValidBudget is Scheduler.Configure's predicate verbatim, extracted so
// callers outside the package can reject a configuration the scheduler itself
// would refuse. Configure calls it, so the two cannot drift.
func ValidBudget(budget Budget) bool {
	return !(budget.MinimumInterval < 0 || budget.FailureBackoff <= 0 || budget.MaximumBackoff < budget.FailureBackoff || budget.QueryLimit < 0 || budget.GrabLimit < 0 || (budget.QueryLimit > 0 || budget.GrabLimit > 0) && budget.LimitWindow <= 0)
}

func (scheduler *Scheduler) Configure(indexerID string, budget Budget) error {
	indexerID = strings.TrimSpace(indexerID)
	if indexerID == "" {
		return ErrIndexerIDRequired
	}
	if !ValidBudget(budget) {
		return ErrInvalidBudget
	}
	scheduler.mu.Lock()
	defer scheduler.mu.Unlock()
	current := scheduler.lanes[indexerID]
	if current == nil {
		current = &lane{gate: make(chan struct{}, 1)}
		scheduler.lanes[indexerID] = current
	}
	current.mu.Lock()
	current.budget = budget
	current.mu.Unlock()
	return nil
}
