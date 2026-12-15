package indexers

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Concurrent reservations through the scheduler's shared memory reservation
// helper never overshoot the limit.
func TestConcurrentReservationsNeverOvershootLimit(t *testing.T) {
	const limit, callers = 5, 64
	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	store := &reservationMemory{reservations: map[string][]time.Time{}}
	scheduler := NewScheduler(callers, store)
	scheduler.now = func() time.Time { return now }
	budget := Budget{FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: limit, LimitWindow: 24 * time.Hour}
	if err := scheduler.Configure("indexer", budget); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var allowed, refused, unexpected atomic.Int32
	start := make(chan struct{})
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			permit, err := scheduler.Acquire(context.Background(), "indexer", WorkloadInteractive)
			if err == nil {
				allowed.Add(1)
				if recordErr := permit.Record(context.Background(), OutcomeSuccess, nil); recordErr != nil {
					unexpected.Add(1)
				}
				return
			}
			var deferred RequestBudgetError
			if errors.As(err, &deferred) {
				refused.Add(1)
				return
			}
			unexpected.Add(1)
		}()
	}
	close(start)
	wg.Wait()
	if unexpected.Load() != 0 {
		t.Fatalf("%d reservations failed unexpectedly", unexpected.Load())
	}
	if got := int(allowed.Load()); got != limit {
		t.Fatalf("reservations allowed=%d want %d", got, limit)
	}
	if got := int(refused.Load()); got != callers-limit {
		t.Fatalf("reservations refused=%d want %d", got, callers-limit)
	}
	if got := len(store.reservations["indexer:query"]); got != limit {
		t.Fatalf("stored reservations=%d want %d", got, limit)
	}
}
