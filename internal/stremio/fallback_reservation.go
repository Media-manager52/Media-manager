package stremio

import (
	"context"
)

// Persist the single reserve attempt before any new retrieval. Repeated player
// retries and process restarts cannot walk the remaining provider list. When
// another concurrent request already reserved a fallback attempt, its choice ID
// is returned so the caller can await the same preparation.
func (u *usenetService) reserveFallback(ctx context.Context, id, other string) (bool, string) {
	for {
		if err := u.waitRecordRemoval(ctx, id); err != nil {
			return false, ""
		}
		u.mu.Lock()
		if _, busy := u.recordRemoving[id]; busy {
			u.mu.Unlock()
			continue
		}
		original := u.streams[id]
		if original == nil {
			u.mu.Unlock()
			return false, ""
		}
		if original.FallbackAttempt != "" {
			if done := original.done; done != nil {
				select {
				case <-done:
				default:
					u.mu.Unlock()
					select {
					case <-done:
					case <-ctx.Done():
						return false, ""
					}
					continue
				}
			}
			existing := original.FallbackAttempt
			wait := u.fallbackPending[id]
			consumed := original.FallbackConsumed
			unconfirmed := original.FallbackUnconfirmed
			if wait == nil && !consumed && unconfirmed {
				snapshot := *original
				snapshot.FallbackUnconfirmed = false
				record := u.queueRecordLocked(id, &snapshot)
				wait = make(chan struct{})
				if u.fallbackPending == nil {
					u.fallbackPending = map[string]chan struct{}{}
				}
				u.fallbackPending[id] = wait
				u.mu.Unlock()
				err := u.writeRecord(record)
				u.mu.Lock()
				if u.streams[id] == original {
					if err == nil {
						u.streams[id] = &snapshot
					} else {
						original.FallbackUnconfirmed = true
					}
				}
				if u.fallbackPending[id] == wait {
					delete(u.fallbackPending, id)
					close(wait)
				}
				u.mu.Unlock()
				if err != nil {
					return false, ""
				}
				continue
			}
			u.mu.Unlock()
			if wait == nil {
				if consumed || unconfirmed {
					return false, ""
				}
				return false, existing
			}
			// Wait until the first reservation is durable (or rolled back)
			// before letting a second request use or replace it.
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return false, ""
			}
		}
		select {
		case <-original.done:
		default:
			u.mu.Unlock()
			return false, ""
		}
		next := *original
		next.FallbackAttempt = other
		next.FallbackConsumed = false
		next.FallbackUnconfirmed = false
		u.streams[id] = &next
		record := u.queueRecordLocked(id, &next)
		wait := make(chan struct{})
		if u.fallbackPending == nil {
			u.fallbackPending = map[string]chan struct{}{}
		}
		u.fallbackPending[id] = wait
		u.mu.Unlock()

		err := u.writeRecord(record)

		u.mu.Lock()
		u.reconcileFallbackReservationWriteLocked(id, &next, original, err)
		if u.fallbackPending[id] == wait {
			delete(u.fallbackPending, id)
			close(wait)
		}
		u.mu.Unlock()
		if err != nil {
			return false, ""
		}
		return true, other
	}
}

// reconcileFallbackReservationWriteLocked keeps a reservation whose rename
// already reached disk, but marks it unconfirmed so no provider is used until
// a later write confirms the directory sync. A pre-rename failure restores the
// prior unreserved record. Caller holds u.mu.
func (u *usenetService) reconcileFallbackReservationWriteLocked(id string, next, original *preparedStream, err error) {
	if err == nil || u.streams[id] != next {
		return
	}
	if replacementCommitted(err) {
		next.FallbackUnconfirmed = true
		return
	}
	u.streams[id] = original
}
