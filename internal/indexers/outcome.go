package indexers

import (
	"context"
	"net/http"
	"time"
)

// Record is the compatibility path for existing callers. Its behavior remains
// instance-scoped for every failure and continues to understand Retry-After.
func (permit *Permit) Record(ctx context.Context, outcome Outcome, headers http.Header) error {
	scope := FailureScopeNone
	if failureOutcome(outcome) {
		scope = FailureScopeInstance
	}
	return permit.recordResult(ctx, RecordResult{Outcome: outcome, Scope: scope}, headers.Get("Retry-After"))
}

func (permit *Permit) recordResult(ctx context.Context, result RecordResult, retryAfter string) error {
	var recordErr error
	permit.once.Do(func() {
		now := permit.scheduler.now().UTC()
		permit.lane.mu.Lock()
		permit.lane.snapshot = computeOutcomeEffectLocked(permit.lane.snapshot, permit.lane.budget, permit.indexerID, result, retryAfter, now)
		snapshot := permit.lane.snapshot
		permit.lane.mu.Unlock()
		if permit.scheduler.store != nil {
			recordErr = permit.scheduler.store.SaveIndexerBudget(ctx, snapshot)
		}
		<-permit.slots()
		<-permit.lane.gate
	})
	return recordErr
}

// computeOutcomeEffectLocked is the single pure implementation of the pacing /
// backoff / cooldown rules. It performs no I/O and mutates no scheduler
// state. backoff() is FNV-deterministic over (indexerID, failures), so the
// function is exactly reproducible.
func computeOutcomeEffectLocked(start Snapshot, budget Budget, indexerID string, result RecordResult, retryAfter string, now time.Time) Snapshot {
	now = now.UTC()
	snapshot := start
	snapshot.IndexerID = indexerID
	snapshot.LastOutcome = result.Outcome
	snapshot.LastOutcomeAt = now
	snapshot.UpdatedAt = now
	snapshot.MinimumInterval = budget.MinimumInterval
	snapshot.NextAllowedAt = now.Add(budget.MinimumInterval)
	switch result.Outcome {
	case OutcomeSuccess, OutcomeNoResults:
		snapshot.ConsecutiveFailure = 0
	case OutcomeRateLimited:
		if result.Scope == FailureScopeInstance {
			snapshot.ConsecutiveFailure++
			deadline := result.RetryAt.UTC()
			if retryAfter != "" {
				if parsed, ok := ParseRetryAfter(retryAfter, now); ok {
					// The provider's wait is bounded: never past the maximum
					// backoff (a year-long Retry-After would block the indexer
					// until someone cleared it), and a wait that is already
					// over (Retry-After: 0) falls back to the normal backoff.
					if ceiling := now.Add(budget.MaximumBackoff); budget.MaximumBackoff > 0 && parsed.After(ceiling) {
						parsed = ceiling
					}
					if !parsed.After(now) {
						parsed = time.Time{}
					}
					deadline = parsed
				}
			}
			if !deadline.IsZero() && deadline.After(snapshot.CooldownUntil) {
				snapshot.CooldownUntil = deadline
			} else {
				snapshot.CooldownUntil = now.Add(backoff(indexerID, snapshot.ConsecutiveFailure, budget))
			}
		}
	case OutcomeSystemFailure:
		if result.Scope == FailureScopeInstance {
			snapshot.ConsecutiveFailure++
			snapshot.CooldownUntil = now.Add(backoff(indexerID, snapshot.ConsecutiveFailure, budget))
		}
	case OutcomeAuthFailed:
		if result.Scope == FailureScopeInstance {
			snapshot.ConsecutiveFailure++
			snapshot.CooldownUntil = now.Add(budget.MaximumBackoff)
		}
	case OutcomeCancelled:
		// A cancelled request still consumes the normal minimum interval.
	}
	return snapshot
}

func failureOutcome(outcome Outcome) bool {
	switch outcome {
	case OutcomeRateLimited, OutcomeAuthFailed, OutcomeSystemFailure:
		return true
	default:
		return false
	}
}
