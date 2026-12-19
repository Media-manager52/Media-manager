package stremio

import (
	"context"
	"sync/atomic"
)

type measurementCostKey struct{}

// The initiator's meter follows the persisted intent into finishPreparation.
// A waiter that reuses that intent never inherits the initiator's charge.
type measurementCost struct {
	cachedOnly bool
	state      atomic.Int32
}

const (
	costReused int32 = iota
	costUnknown
	costPaid
	costFree
)

func meteredPreparation(ctx context.Context, cached bool) (context.Context, *measurementCost) {
	cost := &measurementCost{cachedOnly: cached}
	return context.WithValue(ctx, measurementCostKey{}, cost), cost
}

func (c *measurementCost) record(a *premeasureAttempt) {
	switch c.state.Load() {
	case costPaid:
		a.Grab = true
	case costUnknown:
		a.UnknownCost = true
	}
}
