package stremio

import (
	"time"
)

// consumeFallback records that the single reserved fallback has been attempted
// and failed, so another provider cannot be reserved for the same card.
func (u *usenetService) consumeFallback(id, other string) {
	for {
		u.lockRecordIdle(id)
		old := u.streams[id]
		if old == nil || old.FallbackAttempt != other || old.FallbackConsumed {
			u.mu.Unlock()
			return
		}
		if done := old.done; done != nil {
			select {
			case <-done:
			default:
				u.mu.Unlock()
				<-done
				continue
			}
		}
		next := *old
		next.FallbackConsumed = true
		next.FallbackUnconfirmed = false
		u.streams[id] = &next
		record := u.queueRecordLocked(id, &next)
		u.mu.Unlock()
		if err := u.writeRecord(record); err != nil {
			u.retryRecordWrite(id, record.version)
		}
		return
	}
}

// retryRecordWrite retains a failed fallback-consumption update for ordered
// retries. Each attempt captures the latest in-memory state with a new version
// so it cannot overwrite a newer change or recreate a removed record.
func (u *usenetService) retryRecordWrite(id string, version uint64) {
	var retrier snapshotRetrier
	retrier.schedule(version, func() error {
		for {
			u.mu.Lock()
			current := u.streams[id]
			if current == nil || u.recordRemoving[id] != nil {
				u.mu.Unlock()
				return nil
			}
			if wait := u.fallbackPending[id]; wait != nil {
				u.mu.Unlock()
				<-wait
				continue
			}
			if done := current.done; done != nil {
				select {
				case <-done:
				default:
					u.mu.Unlock()
					<-done
					continue
				}
			}
			record := u.queueRecordLocked(id, current)
			u.mu.Unlock()
			return u.writeRecord(record)
		}
	})
}

// choiceFreshFor matches Media Manager's stream-list expiry: older choices
// can no longer be prepared.
const choiceFreshFor = 6 * time.Hour

// boundReplacement returns the working release already bound to id after its
// own release failed.
func (u *usenetService) boundReplacement(id string) (string, choiceInfo, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	current := u.streams[id]
	if current == nil || current.URL == "" || current.Error != "" {
		return "", choiceInfo{}, false
	}
	select {
	case <-current.done:
	default:
		return "", choiceInfo{}, false
	}
	return current.URL, u.choices[id], true
}
