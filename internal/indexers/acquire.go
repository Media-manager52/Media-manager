package indexers

import (
	"context"
	"strings"
)

// Acquire is the only supported path to an indexer network request. The lane
// token is held until Record or Close, enforcing one request at a time even in
// commissioning and tests.
func (scheduler *Scheduler) Acquire(ctx context.Context, indexerID string, workload Workload) (*Permit, error) {
	indexerID = strings.TrimSpace(indexerID)
	if indexerID == "" {
		return nil, ErrIndexerIDRequired
	}
	lane := scheduler.getLane(indexerID)
	global := scheduler.slots(workload)
	select {
	case lane.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case global <- struct{}{}:
	case <-ctx.Done():
		<-lane.gate
		return nil, ctx.Err()
	}

	if err := scheduler.load(ctx, indexerID, lane); err != nil {
		<-global
		<-lane.gate
		return nil, err
	}
	now := scheduler.now().UTC()
	lane.mu.RLock()
	notBefore := lane.snapshot.NextAllowedAt
	cooldownActive := lane.snapshot.CooldownUntil.After(now)
	if lane.snapshot.CooldownUntil.After(notBefore) {
		notBefore = lane.snapshot.CooldownUntil
	}
	lane.mu.RUnlock()
	if notBefore.After(now) {
		// Browse waits for a pacing slot while retaining the lane. Releasing
		// the global slot during the wait keeps other indexers moving. A
		// failure cooldown, or a pacing interval longer than the browse
		// budget, is still reported immediately.
		if !waitsForPacing(workload) || cooldownActive || notBefore.Sub(now) > maxBrowsePacingWait {
			<-global
			<-lane.gate
			return nil, CooldownError{Until: notBefore}
		}
		<-global
		waitErr := scheduler.wait(ctx, notBefore.Sub(now))
		if waitErr == nil {
			select {
			case global <- struct{}{}:
			case <-ctx.Done():
				waitErr = ctx.Err()
			}
		}
		if waitErr != nil {
			<-lane.gate
			return nil, waitErr
		}
		if err := ctx.Err(); err != nil {
			<-global
			<-lane.gate
			return nil, err
		}
		// No other goroutine can advance this lane while its gate is held.
		// Re-read only to keep the decision explicit and testable.
		now = scheduler.now().UTC()
		lane.mu.RLock()
		notBefore = lane.snapshot.NextAllowedAt
		cooldownActive = lane.snapshot.CooldownUntil.After(now)
		if lane.snapshot.CooldownUntil.After(notBefore) {
			notBefore = lane.snapshot.CooldownUntil
		}
		lane.mu.RUnlock()
		if cooldownActive || notBefore.After(now) {
			<-global
			<-lane.gate
			return nil, CooldownError{Until: notBefore}
		}
	}
	lane.mu.RLock()
	budget := lane.budget
	lane.mu.RUnlock()
	limit, family := requestLimit(workload, budget)
	if limit > 0 && budget.LimitWindow > 0 {
		if reservations, ok := scheduler.store.(ReservationStore); ok {
			retryAt, err := reservations.ReserveIndexerRequest(ctx, indexerID, family, limit, budget.LimitWindow, now)
			if err != nil {
				<-global
				<-lane.gate
				return nil, err
			}
			if !retryAt.IsZero() {
				<-global
				<-lane.gate
				return nil, RequestBudgetError{Until: retryAt}
			}
		}
	}
	return &Permit{scheduler: scheduler, lane: lane, global: global, indexerID: indexerID, workload: workload}, nil
}
