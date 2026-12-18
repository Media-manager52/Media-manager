package indexers

import (
	"errors"
	"time"
)

var (
	ErrIndexerIDRequired = errors.New("indexer ID is required")
	ErrInvalidBudget     = errors.New("invalid indexer budget")
)

const (
	ConservativeQueryLimit = 1000
	ConservativeGrabLimit  = 100
)

type CooldownError struct {
	Until time.Time
}

func (err CooldownError) Error() string      { return "indexer request is deferred by persisted pacing" }
func (err CooldownError) SafeCode() string   { return "indexer_pacing_deferred" }
func (err CooldownError) RetryAt() time.Time { return err.Until.UTC() }

type RequestBudgetError struct {
	Until time.Time
}

func (err RequestBudgetError) Error() string {
	return "indexer request is deferred by its rolling request budget"
}
func (err RequestBudgetError) SafeCode() string   { return "indexer_budget_deferred" }
func (err RequestBudgetError) RetryAt() time.Time { return err.Until.UTC() }

// Pacing floors: no indexer is asked more often than this, whatever its
// stored minimum interval says. OldBoys states 30 requests per minute in its
// rate-limit headers, so two seconds stays within it.
const (
	MinimumPacing        = 3 * time.Second
	OldBoysMinimumPacing = 2 * time.Second
)

func NewznabBudget(minimumIntervalMS int64, queryLimit, grabLimit int, windowSeconds int64) Budget {
	return budgetWithFloor(MinimumPacing, minimumIntervalMS, queryLimit, grabLimit, windowSeconds)
}

// IndexerBudget is NewznabBudget with the pacing floor of the indexer kind.
func IndexerBudget(kind string, minimumIntervalMS int64, queryLimit, grabLimit int, windowSeconds int64) Budget {
	floor := MinimumPacing
	if kind == "oldboys" {
		floor = OldBoysMinimumPacing
	}
	return budgetWithFloor(floor, minimumIntervalMS, queryLimit, grabLimit, windowSeconds)
}

func budgetWithFloor(floor time.Duration, minimumIntervalMS int64, queryLimit, grabLimit int, windowSeconds int64) Budget {
	minimum := time.Duration(minimumIntervalMS) * time.Millisecond
	if minimum < floor {
		minimum = floor
	}
	if queryLimit <= 0 {
		queryLimit = ConservativeQueryLimit
	}
	if grabLimit <= 0 {
		grabLimit = ConservativeGrabLimit
	}
	window := time.Duration(windowSeconds) * time.Second
	if window <= 0 {
		window = 24 * time.Hour
	}
	return Budget{MinimumInterval: minimum, FailureBackoff: 15 * time.Second, MaximumBackoff: 30 * time.Minute, QueryLimit: queryLimit, GrabLimit: grabLimit, LimitWindow: window}
}
