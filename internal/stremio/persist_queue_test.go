package stremio

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPersistenceRetriesInMutationOrder(t *testing.T) {
	var attempts []int
	q := newPersistQueue("test", func(_ context.Context, i int) error {
		attempts = append(attempts, i)
		if len(attempts) < 3 {
			return errors.New("temporary outage")
		}
		return nil
	})
	q.enqueue(1)
	q.enqueue(2)
	q.close()
	if !slices.Equal(attempts, []int{1, 1, 1, 2}) {
		t.Fatalf("attempts=%v", attempts)
	}
}

func TestPersistenceOverloadAndConcurrentShutdown(t *testing.T) {
	stalled := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	q := newPersistQueue("test", func(ctx context.Context, _ int) error {
		once.Do(func() { close(started) })
		select {
		case <-stalled:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	q.enqueue(1)
	<-started
	done := make(chan struct{})
	go func() {
		for i := range persistCapacity + 1 {
			q.enqueue(i)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		close(stalled)
		t.Fatal("producer blocked behind database")
	}
	if got := q.dropped.Load(); got != 1 {
		t.Errorf("dropped %d", got)
	}
	if snap := q.snapshot(); snap.Name != "test" || snap.Dropped != 1 || snap.Failed != 0 {
		t.Errorf("snapshot=%+v", snap)
	}
	close(stalled)
	var wg sync.WaitGroup
	wg.Go(q.close)
	wg.Go(q.close)
	wg.Go(func() {
		for i := range 50 {
			q.enqueue(i)
		}
	})
	wg.Wait()
	q.enqueue(3)
}

func TestPersistenceEnqueueWaitReportsSuccessAndExhaustedRetries(t *testing.T) {
	var calls atomic.Int32
	options := defaultPersistQueueOptions()
	options.attemptTimeout = time.Second
	options.retryBase = time.Millisecond
	options.retryMax = 2 * time.Millisecond
	options.drainTimeout = 100 * time.Millisecond
	options.cancelWait = 100 * time.Millisecond
	q := newPersistQueueWithOptions("test", func(_ context.Context, op int) error {
		if op != 2 {
			return nil
		}
		calls.Add(1)
		return errors.New("database unavailable")
	}, options)
	defer q.close()

	if err := q.enqueueWait(context.Background(), 1); err != nil {
		t.Fatalf("successful enqueueWait: %v", err)
	}
	if err := q.enqueueWait(context.Background(), 2); err == nil {
		t.Fatal("enqueueWait succeeded despite exhausted retries")
	}
	if got := calls.Load(); got != 10 {
		t.Fatalf("failed update attempts = %d, want 10", got)
	}
	_, dropped, failed := q.stats()
	if dropped != 0 || failed != 1 {
		t.Fatalf("stats dropped=%d failed=%d, want 0/1", dropped, failed)
	}
}

func TestPersistenceEnqueueWaitFailsWhenQueueIsFull(t *testing.T) {
	stalled := make(chan struct{})
	started := make(chan struct{})
	options := defaultPersistQueueOptions()
	options.drainTimeout = 100 * time.Millisecond
	options.cancelWait = 100 * time.Millisecond
	q := newPersistQueueWithOptions("test", func(ctx context.Context, _ int) error {
		select {
		case <-started:
		default:
			close(started)
		}
		select {
		case <-stalled:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}, options)
	q.enqueue(1)
	<-started
	for i := 0; i < persistCapacity; i++ {
		q.enqueue(i)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := q.enqueueWait(ctx, 2)
	close(stalled)
	q.close()
	if !errors.Is(err, errPersistQueueFull) {
		t.Fatalf("enqueueWait on a full queue = %v, want errPersistQueueFull", err)
	}
}

func TestPersistenceShutdownAnswersPendingWaiters(t *testing.T) {
	started := make(chan struct{})
	options := defaultPersistQueueOptions()
	options.drainTimeout = 20 * time.Millisecond
	options.cancelWait = 200 * time.Millisecond
	q := newPersistQueueWithOptions("test", func(ctx context.Context, op int) error {
		if op == 1 {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}, options)
	q.enqueue(1)
	<-started

	waiter := make(chan error, 1)
	go func() { waiter <- q.enqueueWait(context.Background(), 2) }()
	deadline := time.Now().Add(time.Second)
	for {
		if depth, _, _ := q.stats(); depth == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pending waiter was not enqueued")
		}
		time.Sleep(time.Millisecond)
	}
	closed := make(chan struct{})
	go func() {
		q.close()
		close(closed)
	}()
	select {
	case err := <-waiter:
		if err == nil {
			t.Fatal("pending waiter reported success during shutdown")
		}
	case <-time.After(time.Second):
		t.Fatal("pending waiter remained blocked during shutdown")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("queue close did not finish")
	}
}

func TestServerPersistQueuesDoesNotBlockOnHeldTrackerLock(t *testing.T) {
	health := newPersistQueue("release health main", func(context.Context, healthPersistOp) error { return nil })
	t.Cleanup(health.close)
	tracker := &playbackTracker{}
	tracker.mu.Lock()
	locked := true
	t.Cleanup(func() {
		if locked {
			tracker.mu.Unlock()
		}
	})
	server := &Server{tracker: tracker, profiles: []*addon{{usenet: &usenetService{healthWriter: health}}}}
	done := make(chan []PersistQueueStats, 1)
	go func() { done <- server.PersistQueues() }()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Name != "release health main" {
			t.Fatalf("PersistQueues while tracker lock held = %+v, want health queue only", got)
		}
	case <-time.After(time.Second):
		t.Fatal("PersistQueues blocked on tracker mutex")
	}
	tracker.mu.Unlock()
	locked = false
}

func TestServerPersistQueuesReportsAllConcreteQueuesSorted(t *testing.T) {
	playback := newPersistQueue("playback", func(context.Context, playbackPersistOp) error { return nil })
	sharing := newPersistQueue("sharing-alerts", func(context.Context, sharingPersistOp) error { return nil })
	health := newPersistQueue("release health main", func(context.Context, healthPersistOp) error { return nil })
	t.Cleanup(func() {
		playback.close()
		sharing.close()
		health.close()
	})
	tracker := &playbackTracker{writer: playback}
	tracker.sharing.writer = sharing
	server := &Server{tracker: tracker, profiles: []*addon{{usenet: &usenetService{healthWriter: health}}}}
	got := server.PersistQueues()
	names := make([]string, len(got))
	for i, stats := range got {
		names[i] = stats.Name
	}
	if want := []string{"playback", "release health main", "sharing-alerts"}; !slices.Equal(names, want) {
		t.Fatalf("queue names = %v, want %v", names, want)
	}
}
