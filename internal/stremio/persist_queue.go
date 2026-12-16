package stremio

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

var (
	errPersistQueueClosed = errors.New("persist queue closed")
	errPersistQueueFull   = errors.New("persist queue full")
)

// persistQueue keeps idempotent database operations in mutation order. The
// producer holds the corresponding tracker/health lock and never waits on
// storage unless it explicitly uses enqueueWait. Only the worker performs I/O,
// including overload reports.
type persistQueue[T any] struct {
	mu           sync.Mutex
	closed       bool
	ch           chan persistQueueItem[T]
	done         chan struct{}
	cancel       context.CancelFunc
	dropped      atomic.Uint64
	droppedTotal atomic.Uint64
	failed       atomic.Uint64
	name         string
	options      persistQueueOptions
}

type persistQueueItem[T any] struct {
	op   T
	done chan error
}

type persistQueueOptions struct {
	attemptTimeout time.Duration
	retryBase      time.Duration
	retryMax       time.Duration
	drainTimeout   time.Duration
	cancelWait     time.Duration
}

const persistCapacity = 4096

func defaultPersistQueueOptions() persistQueueOptions {
	return persistQueueOptions{
		attemptTimeout: 10 * time.Second,
		retryBase:      100 * time.Millisecond,
		retryMax:       5 * time.Second,
		drainTimeout:   5 * time.Second,
		cancelWait:     time.Second,
	}
}

func newPersistQueue[T any](name string, apply func(context.Context, T) error) *persistQueue[T] {
	return newPersistQueueWithOptions(name, apply, defaultPersistQueueOptions())
}

func newPersistQueueWithOptions[T any](name string, apply func(context.Context, T) error, options persistQueueOptions) *persistQueue[T] {
	ctx, cancel := context.WithCancel(context.Background())
	q := &persistQueue[T]{
		ch:      make(chan persistQueueItem[T], persistCapacity),
		done:    make(chan struct{}),
		cancel:  cancel,
		name:    name,
		options: options,
	}
	go q.run(ctx, apply)
	return q
}

func (q *persistQueue[T]) run(ctx context.Context, apply func(context.Context, T) error) {
	defer close(q.done)
	defer q.cancel()
	for item := range q.ch {
		if n := q.dropped.Swap(0); n != 0 {
			logf("%s: queue full, failed to retain %d updates", q.name, n)
		}
		err := q.apply(ctx, apply, item.op)
		if err != nil && ctx.Err() != nil {
			// The operation was interrupted by shutdown, so report that failure
			// to any waiter and to every update still queued behind it.
			q.failed.Add(1)
			q.deliver(item, ctx.Err())
			if pending := q.failPending(ctx.Err()); pending > 0 {
				q.failed.Add(uint64(pending))
				logf("%s: shutdown timed out, failed to save %d updates", q.name, pending)
			}
			return
		}
		if err != nil {
			q.failed.Add(1)
			logf("%s: update failed after 10 attempts (%T)", q.name, err)
		}
		q.deliver(item, err)
	}
}

func (q *persistQueue[T]) apply(ctx context.Context, apply func(context.Context, T) error, op T) error {
	var lastErr error
	for attempt := 0; attempt < 10; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		work, stop := context.WithTimeout(ctx, q.options.attemptTimeout)
		err := apply(work, op)
		stop()
		if err == nil {
			return nil
		}
		lastErr = err
		if attempt == 9 {
			return lastErr
		}
		if attempt == 0 {
			logf("%s: write failed, retrying (%T)", q.name, err)
		}
		timer := time.NewTimer(min(q.options.retryBase<<attempt, q.options.retryMax))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func (q *persistQueue[T]) deliver(item persistQueueItem[T], err error) {
	if item.done != nil {
		item.done <- err
		close(item.done)
	}
}

// failPending drains updates left in the channel after shutdown and answers
// their waiters so an HTTP handler cannot remain blocked forever.
func (q *persistQueue[T]) failPending(err error) int {
	failed := 0
	for {
		select {
		case item, ok := <-q.ch:
			if !ok {
				return failed
			}
			failed++
			q.deliver(item, err)
		default:
			return failed
		}
	}
}

func (q *persistQueue[T]) enqueueItem(item persistQueueItem[T]) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return errPersistQueueClosed
	}
	select {
	case q.ch <- item:
		return nil
	default:
		q.droppedTotal.Add(1)
		q.dropped.Add(1)
		return errPersistQueueFull
	}
}

// enqueue appends an idempotent update without waiting for storage.
func (q *persistQueue[T]) enqueue(op T) {
	if q == nil {
		return
	}
	_ = q.enqueueItem(persistQueueItem[T]{op: op})
}

// enqueueWait appends an update and waits until it has been durably applied,
// failed after all retries, or the caller's context ends.
func (q *persistQueue[T]) enqueueResult(op T) (<-chan error, error) {
	if q == nil {
		return nil, errPersistQueueClosed
	}
	item := persistQueueItem[T]{op: op, done: make(chan error, 1)}
	if err := q.enqueueItem(item); err != nil {
		return nil, err
	}
	return item.done, nil
}

func (q *persistQueue[T]) enqueueWait(ctx context.Context, op T) error {
	if q == nil {
		return errPersistQueueClosed
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	done, err := q.enqueueResult(op)
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *persistQueue[T]) close() {
	if q == nil {
		return
	}
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.ch)
	}
	q.mu.Unlock()
	// Drain normally, but never let a database outage hang process shutdown.
	select {
	case <-q.done:
		return
	case <-time.After(q.options.drainTimeout):
		q.cancel()
	}
	select {
	case <-q.done:
	case <-time.After(q.options.cancelWait):
		logf("%s: worker did not stop within shutdown grace period", q.name)
	}
}

func (q *persistQueue[T]) stats() (depth int, dropped, failed uint64) {
	if q == nil {
		return 0, 0, 0
	}
	return len(q.ch), q.droppedTotal.Load(), q.failed.Load()
}

// PersistQueueStats is the live state of one durable-write queue. Counts are
// cumulative for the process lifetime and contain no payload data.
type PersistQueueStats struct {
	Name    string `json:"name"`
	Depth   int    `json:"depth"`
	Dropped uint64 `json:"dropped"`
	Failed  uint64 `json:"failed"`
}

func (q *persistQueue[T]) snapshot() PersistQueueStats {
	depth, dropped, failed := q.stats()
	stats := PersistQueueStats{Depth: depth, Dropped: dropped, Failed: failed}
	if q != nil {
		stats.Name = q.name
	}
	return stats
}
