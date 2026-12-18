package indexers

import (
	"context"
	"sync"
	"time"
)

type Workload string

const (
	// WorkloadFeed reads an indexer's newest uploads. Like browse it waits for
	// the next pacing slot; it is charged to the query allowance.
	WorkloadFeed          Workload = "feed"
	WorkloadInteractive   Workload = "interactive"
	WorkloadCommissioning Workload = "commissioning"
	WorkloadRetrieval     Workload = "retrieval"
	WorkloadBackground    Workload = "background"
	// WorkloadBrowse is a viewer-facing indexer search. Unlike other
	// interactive acquisition traffic it waits for the remainder of the
	// per-indexer minimum interval while holding the lane, so a continuous
	// background recovery sweep cannot keep taking the next pacing slot.
	WorkloadBrowse Workload = "browse"
)

type Outcome string

const (
	OutcomeSuccess       Outcome = "success"
	OutcomeNoResults     Outcome = "no_results"
	OutcomeRateLimited   Outcome = "rate_limited"
	OutcomeAuthFailed    Outcome = "auth_failed"
	OutcomeSystemFailure Outcome = "system_failure"
	OutcomeCancelled     Outcome = "cancelled"
)

// FailureScope controls whether a failed request may back off the whole
// indexer. Operation-specific status remains the responsibility of the caller;
// the scheduler needs only enough scope to avoid penalizing unrelated work.
type FailureScope string

const (
	FailureScopeNone     FailureScope = "none"
	FailureScopeInstance FailureScope = "instance"
)

// RecordResult contains only protocol-neutral scheduling information. RetryAt
// is used as an explicit instance-wide rate-limit deadline when applicable.
type RecordResult struct {
	Outcome Outcome
	Scope   FailureScope
	RetryAt time.Time
}

type Budget struct {
	MinimumInterval time.Duration `json:"minimum_interval"`
	FailureBackoff  time.Duration `json:"failure_backoff"`
	MaximumBackoff  time.Duration `json:"maximum_backoff"`
	QueryLimit      int           `json:"query_limit"`
	GrabLimit       int           `json:"grab_limit"`
	LimitWindow     time.Duration `json:"limit_window"`
}

type Snapshot struct {
	IndexerID          string    `json:"indexer_id"`
	NextAllowedAt      time.Time `json:"next_allowed_at"`
	CooldownUntil      time.Time `json:"cooldown_until"`
	ConsecutiveFailure uint32    `json:"consecutive_failure"`
	LastOutcome        Outcome   `json:"last_outcome"`
	// LastOutcomeAt is the authoritative time of the last outcome-producing
	// request. It is separate from UpdatedAt, which is a read-model
	// observation timestamp that pacing-only writes also advance. A pre-send
	// pacing write must not refresh the apparent time of a historical
	// outcome. Durable separation is provided by migration 0035
	// (indexer_budget_state.last_outcome_at); a NULL durable value means the
	// time of the last outcome is not known and is never synthesized from
	// UpdatedAt.
	LastOutcomeAt time.Time `json:"last_outcome_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	// MinimumInterval is the scheduler configuration bound to this snapshot
	// read. Legacy reads carry the durable minimum_interval_ms; the
	// transmission-boundary cross-check compares it against the permit-bound
	// snapshot.
	MinimumInterval time.Duration `json:"minimum_interval"`
	// Revision is the durable indexer_budget_state revision. It is zero when
	// no row exists and is otherwise the exact persisted revision.
	Revision uint64 `json:"revision"`
}

type SnapshotStore interface {
	LoadIndexerBudget(context.Context, string) (Snapshot, error)
	SaveIndexerBudget(context.Context, Snapshot) error
}

type ReservationStore interface {
	ReserveIndexerRequest(context.Context, string, string, int, time.Duration, time.Time) (time.Time, error)
}

type Scheduler struct {
	mu     sync.Mutex
	lanes  map[string]*lane
	global chan struct{}
	// browse holds the in-flight slots for viewer stream lists. A list asks
	// every indexer at once, so sharing the four background slots made it
	// wait for two or three rounds of requests (6-11 s in production) behind
	// background searches. Per-indexer pacing, the one-request-per-indexer
	// lane and the query budgets still apply unchanged.
	browse chan struct{}
	store  SnapshotStore
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
}

type lane struct {
	mu       sync.RWMutex
	gate     chan struct{}
	budget   Budget
	snapshot Snapshot
	loaded   bool
}

type Permit struct {
	scheduler *Scheduler
	lane      *lane
	// global is the in-flight pool this permit holds a slot in; nil means
	// the scheduler's global pool.
	global    chan struct{}
	indexerID string
	workload  Workload
	once      sync.Once
}
