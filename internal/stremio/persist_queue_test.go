package stremio

import (
	"context"
	"errors"
	"slices"
	"sync"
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
