package indexers

import (
	"context"
	"time"
)

// BackgroundQueryLimit is the part of an indexer's query allowance that
// background discovery may use: the first 60%. The remaining 40% stays
// reserved for searches the owner or a new request starts. Measured use was
// about 3,000 queries a day against allowances of 10,000-20,000, so the
// earlier 20% share deferred most background searches with quota unused.
func BackgroundQueryLimit(queryLimit int) int {
	limit := int(int64(queryLimit) * 3 / 5)
	if limit < 1 {
		limit = 1
	}
	return limit
}

func requestLimit(workload Workload, budget Budget) (int, string) {
	if workload == WorkloadRetrieval {
		return budget.GrabLimit, "grab"
	}
	if workload == WorkloadBackground {
		// Use the same persisted family as interactive queries so background
		// work can use at most the first part of the provider's total allowance.
		return BackgroundQueryLimit(budget.QueryLimit), "query"
	}
	return budget.QueryLimit, "query"
}

func (permit *Permit) slots() chan struct{} {
	if permit.global != nil {
		return permit.global
	}
	return permit.scheduler.global
}

func (permit *Permit) Close() { _ = permit.Record(context.Background(), OutcomeCancelled, nil) }

func (scheduler *Scheduler) Snapshot(indexerID string) Snapshot {
	lane := scheduler.getLane(indexerID)
	lane.mu.RLock()
	defer lane.mu.RUnlock()
	return lane.snapshot
}

func (scheduler *Scheduler) getLane(indexerID string) *lane {
	scheduler.mu.Lock()
	defer scheduler.mu.Unlock()
	current := scheduler.lanes[indexerID]
	if current == nil {
		current = &lane{gate: make(chan struct{}, 1), budget: Budget{MinimumInterval: 2 * time.Second, FailureBackoff: 15 * time.Second, MaximumBackoff: 30 * time.Minute}}
		scheduler.lanes[indexerID] = current
	}
	return current
}

func (scheduler *Scheduler) load(ctx context.Context, indexerID string, lane *lane) error {
	lane.mu.Lock()
	if lane.loaded {
		lane.mu.Unlock()
		return nil
	}
	lane.loaded = true
	if scheduler.store == nil {
		lane.snapshot.IndexerID = indexerID
		lane.mu.Unlock()
		return nil
	}
	lane.mu.Unlock()
	snapshot, err := scheduler.store.LoadIndexerBudget(ctx, indexerID)
	if err != nil {
		lane.mu.Lock()
		lane.loaded = false
		lane.mu.Unlock()
		return err
	}
	if snapshot.IndexerID == "" {
		snapshot.IndexerID = indexerID
	}
	lane.mu.Lock()
	lane.snapshot = snapshot
	lane.mu.Unlock()
	return nil
}
