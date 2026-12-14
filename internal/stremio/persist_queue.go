package stremio

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// persistQueue keeps idempotent database operations in mutation order. The
// producer holds the corresponding tracker/health lock and never waits on
// storage. Only the worker performs I/O, including overload reports.
type persistQueue[T any] struct {
	mu      sync.Mutex
	closed  bool
	ch      chan T
	done    chan struct{}
	cancel  context.CancelFunc
	dropped atomic.Uint64
	name    string
}

const persistCapacity = 4096

func newPersistQueue[T any](name string, apply func(context.Context, T) error) *persistQueue[T] {
	ctx, cancel := context.WithCancel(context.Background())
	q := &persistQueue[T]{ch: make(chan T, persistCapacity), done: make(chan struct{}), cancel: cancel, name: name}
	go func() {
		defer close(q.done)
		defer cancel()
		for op := range q.ch {
			if n := q.dropped.Swap(0); n != 0 {
				logf("%s: queue full, failed to retain %d updates", q.name, n)
			}
			for attempt := 0; ; attempt++ {
				if ctx.Err() != nil {
					logf("%s: shutdown timed out, failed to save %d updates", q.name, len(q.ch)+1)
					return
				}
				work, stop := context.WithTimeout(ctx, 10*time.Second)
				err := apply(work, op)
				stop()
				if err == nil {
					break
				}
				if attempt == 9 {
					logf("%s: update failed after 10 attempts (%T)", q.name, err)
					break
				}
				if attempt == 0 {
					logf("%s: write failed, retrying (%T)", q.name, err)
				}
				select {
				case <-ctx.Done():
				case <-time.After(min(100*time.Millisecond<<attempt, 5*time.Second)):
				}
			}
		}
	}()
	return q
}

func (q *persistQueue[T]) enqueue(op T) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	select {
	case q.ch <- op:
	default:
		q.dropped.Add(1)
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
	case <-time.After(5 * time.Second):
		q.cancel()
	}
}
