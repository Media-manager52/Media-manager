package stremio

import (
	"context"
	"errors"
	"time"
)

// Budgets for the outbound calls made while a catalog row is built. They are
// variables rather than constants so tests can shorten them; production uses
// the defaults below.
var (
	// catalogResponseBudget is the most one catalog row may wait for its
	// dependencies before it answers with cached or partial data.
	catalogResponseBudget = 3 * time.Second
	// tmdbRequestBudget bounds one TMDb request inside that row.
	tmdbRequestBudget = 2 * time.Second
)

// dependencyBudget is the part of the catalog budget one outbound dependency
// may use, leaving a little room to answer with cached data before the row's
// own deadline.
func dependencyBudget() time.Duration {
	budget := catalogResponseBudget * 2 / 3
	if budget <= 0 {
		return catalogResponseBudget
	}
	return budget
}

// withBudget returns a context limited to budget, never extending a tighter
// deadline the caller already set. The returned context always has a deadline.
func withBudget(parent context.Context, budget time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	if budget <= 0 {
		budget = catalogResponseBudget
	}
	if deadline, ok := parent.Deadline(); ok && time.Until(deadline) <= budget {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, budget)
}

// isTimeout reports whether err or ctx ended because a deadline passed.
func isTimeout(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)
}
