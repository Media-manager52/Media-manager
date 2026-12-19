package acquisition

import (
	"context"
	"errors"
	"sync/atomic"
)

// BackgroundPreparation only restricts work. A cache-only choice may not
// become a paid grab if evicted while waiting. The initiating request owns
// the grab, including on an AltMount failure. Shared callers pay nothing.
type BackgroundPreparation struct {
	CacheOnly bool
	requested atomic.Bool
}

type backgroundPreparationKey struct{}

var ErrBackgroundDeferred = errors.New("background preparation deferred")

func (b *BackgroundPreparation) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundPreparationKey{}, b)
}

func (b *BackgroundPreparation) Requested() bool { return b.requested.Load() }

func backgroundPreparation(ctx context.Context) *BackgroundPreparation {
	b, _ := ctx.Value(backgroundPreparationKey{}).(*BackgroundPreparation)
	return b
}

func (b *BackgroundPreparation) requestGuard(guard func(context.Context) error) func(context.Context) error {
	if b == nil {
		return guard
	}
	return func(ctx context.Context) error {
		if err := guard(ctx); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// The adapter runs this after pacing and repeats it on each redirect.
		b.requested.Store(true)
		return nil
	}
}
