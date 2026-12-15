package indexers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type countingReservationStore struct {
	reservationMemory
	saves int
}

func (store *countingReservationStore) SaveIndexerBudget(ctx context.Context, snapshot Snapshot) error {
	store.saves++
	return store.reservationMemory.SaveIndexerBudget(ctx, snapshot)
}

// A reservation at the daily limit is refused without consuming another unit
// of budget.
func TestReservationRefusedAtLimitWithoutConsumingBudget(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	const window = 24 * time.Hour
	for _, test := range []struct {
		name     string
		workload Workload
		family   string
		limit    int
	}{
		{name: "query daily limit", workload: WorkloadInteractive, family: "query", limit: 2},
		{name: "grab daily limit", workload: WorkloadRetrieval, family: "grab", limit: 1},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &reservationMemory{reservations: map[string][]time.Time{}}
			scheduler := NewScheduler(4, store)
			scheduler.now = func() time.Time { return now }
			budget := Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, GrabLimit: 100, LimitWindow: window}
			if test.family == "query" {
				budget.QueryLimit = test.limit
			} else {
				budget.GrabLimit = test.limit
			}
			if err := scheduler.Configure("indexer", budget); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < test.limit; i++ {
				permit, err := scheduler.Acquire(context.Background(), "indexer", test.workload)
				if err != nil {
					t.Fatalf("reservation %d: %v", i+1, err)
				}
				if err := permit.Record(context.Background(), OutcomeSuccess, nil); err != nil {
					t.Fatal(err)
				}
			}
			key := "indexer:" + test.family
			if got := len(store.reservations[key]); got != test.limit {
				t.Fatalf("reservations=%d want %d", got, test.limit)
			}
			permit, err := scheduler.Acquire(context.Background(), "indexer", test.workload)
			var deferred RequestBudgetError
			if permit != nil || !errors.As(err, &deferred) {
				t.Fatalf("acquire beyond limit = %v, %v; want RequestBudgetError", permit, err)
			}
			if got := deferred.RetryAt(); !got.Equal(now.Add(window)) {
				t.Fatalf("retry at %s want %s", got, now.Add(window))
			}
			if got := len(store.reservations[key]); got != test.limit {
				t.Fatalf("refusal consumed budget: reservations=%d want %d", got, test.limit)
			}
		})
	}
}

// A rate-limit answer blocks searches through the whole cooldown, then lets
// exactly one search through before normal pacing resumes.
func TestRateLimitCooldownBlocksUntilExpiryThenAllowsExactlyOne(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	for _, test := range []struct {
		name, retryAfter string
		cooldown         time.Duration
	}{
		{name: "retry after 30 seconds", retryAfter: "30", cooldown: 30 * time.Second},
		{name: "retry after 90 seconds", retryAfter: "90", cooldown: 90 * time.Second},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			current := now
			store := &reservationMemory{reservations: map[string][]time.Time{}}
			scheduler := NewScheduler(4, store)
			scheduler.now = func() time.Time { return current }
			scheduler.wait = func(_ context.Context, delay time.Duration) error {
				current = current.Add(delay)
				return nil
			}
			budget := Budget{MinimumInterval: 3 * time.Second, FailureBackoff: time.Second, MaximumBackoff: 5 * time.Minute, QueryLimit: 100, LimitWindow: time.Hour}
			if err := scheduler.Configure("indexer", budget); err != nil {
				t.Fatal(err)
			}
			permit, err := scheduler.Acquire(context.Background(), "indexer", WorkloadBrowse)
			if err != nil {
				t.Fatal(err)
			}
			headers := make(http.Header)
			headers.Set("Retry-After", test.retryAfter)
			if err := permit.Record(context.Background(), OutcomeRateLimited, headers); err != nil {
				t.Fatal(err)
			}
			until := now.Add(test.cooldown)
			if got := scheduler.Snapshot("indexer").CooldownUntil; !got.Equal(until) {
				t.Fatalf("cooldown until %s want %s", got, until)
			}
			for _, at := range []time.Time{now, until.Add(-time.Second)} {
				current = at
				_, err = scheduler.Acquire(context.Background(), "indexer", WorkloadBrowse)
				var deferred CooldownError
				if !errors.As(err, &deferred) || !deferred.RetryAt().Equal(until) {
					t.Fatalf("at %s acquire error=%v, want CooldownError until %s", at, err, until)
				}
			}
			if got := len(store.reservations["indexer:query"]); got != 1 {
				t.Fatalf("blocked attempts consumed budget: reservations=%d want 1", got)
			}
			if len(scheduler.browse) != 0 || len(scheduler.getLane("indexer").gate) != 0 {
				t.Fatalf("blocked attempt leaked capacity: browse=%d lane=%d", len(scheduler.browse), len(scheduler.getLane("indexer").gate))
			}
			current = until
			permit, err = scheduler.Acquire(context.Background(), "indexer", WorkloadBrowse)
			if err != nil {
				t.Fatalf("search at cooldown expiry: %v", err)
			}
			if err := permit.Record(context.Background(), OutcomeSuccess, nil); err != nil {
				t.Fatal(err)
			}
			if got := len(store.reservations["indexer:query"]); got != 2 {
				t.Fatalf("reservations after expiry=%d want 2", got)
			}
			_, err = scheduler.Acquire(context.Background(), "indexer", WorkloadInteractive)
			var deferred CooldownError
			if !errors.As(err, &deferred) || !deferred.RetryAt().Equal(until.Add(budget.MinimumInterval)) {
				t.Fatalf("second search after cooldown error=%v, want pacing deferral until %s", err, until.Add(budget.MinimumInterval))
			}
		})
	}
}

// Viewer-facing browse searches use their own concurrency pool, so a
// premeasure search queued behind the shared pool is served only after the
// viewer search.
func TestViewerSearchServedBeforeQueuedPremeasureSearch(t *testing.T) {
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	scheduler := NewScheduler(1, nil)
	scheduler.now = func() time.Time { return now }
	budget := Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, LimitWindow: time.Hour}
	for _, indexer := range []string{"premeasure", "viewer"} {
		if err := scheduler.Configure(indexer, budget); err != nil {
			t.Fatal(err)
		}
	}
	held, err := scheduler.Acquire(context.Background(), "premeasure", WorkloadInteractive)
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		permit *Permit
		err    error
	}
	done := make(chan outcome, 1)
	started := make(chan struct{})
	go func() {
		close(started)
		permit, err := scheduler.Acquire(context.Background(), "premeasure", WorkloadBackground)
		done <- outcome{permit, err}
	}()
	<-started
	viewer, err := scheduler.Acquire(context.Background(), "viewer", WorkloadBrowse)
	if err != nil {
		t.Fatalf("viewer search was not served ahead of queued premeasure search: %v", err)
	}
	select {
	case got := <-done:
		t.Fatalf("premeasure search ran before the viewer search was served: %v", got.err)
	default:
	}
	if err := viewer.Record(context.Background(), OutcomeSuccess, nil); err != nil {
		t.Fatal(err)
	}
	if err := held.Record(context.Background(), OutcomeSuccess, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		got.permit.Close()
	case <-time.After(time.Second):
		t.Fatal("queued premeasure search never resumed")
	}
}

// Releasing a permit twice returns its capacity exactly once and saves the
// pacing snapshot once, so idempotent release cannot corrupt scheduler pools.
func TestIdempotentReleaseOfUnusedReservation(t *testing.T) {
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	store := &countingReservationStore{reservationMemory: reservationMemory{reservations: map[string][]time.Time{}}}
	scheduler := NewScheduler(1, store)
	scheduler.now = func() time.Time { return now }
	budget := Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 10, LimitWindow: time.Hour}
	if err := scheduler.Configure("indexer", budget); err != nil {
		t.Fatal(err)
	}
	permit, err := scheduler.Acquire(context.Background(), "indexer", WorkloadInteractive)
	if err != nil {
		t.Fatal(err)
	}
	if err := permit.Record(context.Background(), OutcomeSuccess, nil); err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		permit.Close()
		permit.Close()
		close(released)
	}()
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("repeated release did not return immediately")
	}
	if store.saves != 1 {
		t.Fatalf("snapshot saved %d times, want 1", store.saves)
	}
	if len(scheduler.global) != 0 || len(scheduler.getLane("indexer").gate) != 0 {
		t.Fatalf("capacity after idempotent release: global=%d lane=%d", len(scheduler.global), len(scheduler.getLane("indexer").gate))
	}
	if got := len(store.reservations["indexer:query"]); got != 1 {
		t.Fatalf("release returned request budget: reservations=%d want 1", got)
	}
	next, err := scheduler.Acquire(context.Background(), "indexer", WorkloadInteractive)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if len(scheduler.global) != 1 || len(scheduler.getLane("indexer").gate) != 1 || len(store.reservations["indexer:query"]) != 2 {
		t.Fatalf("later request did not take exactly one slot and reservation: global=%d lane=%d reservations=%d",
			len(scheduler.global), len(scheduler.getLane("indexer").gate), len(store.reservations["indexer:query"]))
	}
}
