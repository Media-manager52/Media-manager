package stremio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const stateRecordPruneInterval = time.Hour

// persistReadyChoice stores only a verified local path, never a new preparation
// intent. Its state is the same durable record prepare reads after a restart.
func (u *usenetService) persistReadyChoice(id, raw string, t target, info ...choiceInfo) error {
	return u.persistReadyChoiceWithFallback(id, raw, t, false, info...)
}

func (u *usenetService) persistReadyChoiceWithFallback(id, raw string, t target, consumeFallback bool, info ...choiceInfo) error {
	prepared, ok := preparedPath(raw)
	if !releaseIDPattern.MatchString(id) || !ok || !u.validPrepared(prepared) {
		return errors.New("invalid ready stream")
	}
	for attempt := 0; ; attempt++ {
		if attempt >= maxRecordReadAttempts {
			return errors.New("Kunne ikke læse klargøringen. Prøv igen.")
		}
		u.lockRecordIdle(id)
		// A concurrent playback check may have rejected the file since lookup.
		if u.blockedLocked(fileHealthKey(prepared)) {
			u.mu.Unlock()
			return errors.New("unhealthy ready stream")
		}
		old := u.streams[id]
		resident := old != nil
		if old == nil {
			read := u.beginRecordReadLocked(id)
			u.mu.Unlock()
			rawRecord, err := os.ReadFile(u.recordPath(id))
			var saved *preparedStream
			switch {
			case err == nil:
				var decoded preparedStream
				if err := json.Unmarshal(rawRecord, &decoded); err != nil {
					u.mu.Lock()
					u.finishRecordReadLocked(id, read)
					u.mu.Unlock()
					return fmt.Errorf("decode choice record: %w", err)
				}
				decoded.done = make(chan struct{})
				close(decoded.done)
				saved = &decoded
			case !os.IsNotExist(err):
				u.mu.Lock()
				u.finishRecordReadLocked(id, read)
				u.mu.Unlock()
				return fmt.Errorf("read choice record: %w", err)
			}
			u.mu.Lock()
			current := u.finishRecordReadLocked(id, read)
			if saved != nil {
				old = saved
			}
			if ch, removing := u.recordRemoving[id]; removing {
				u.mu.Unlock()
				<-ch
				continue
			}
			if wait := u.fallbackPending[id]; wait != nil {
				u.mu.Unlock()
				<-wait
				continue
			}
			if u.blockedLocked(fileHealthKey(prepared)) {
				u.mu.Unlock()
				return errors.New("unhealthy ready stream")
			}
			if !current || u.streams[id] != nil {
				u.mu.Unlock()
				continue
			}
			resident = false
		}
		if old != nil {
			select {
			case <-old.done:
			default:
				u.mu.Unlock()
				return errors.New("stream preparation is still running")
			}
			// A choice that gained (or changed) its measurement is saved again:
			// after a restart it must still play the measured upload.
			sameChoice := len(info) == 0 || old.Choice != nil && *old.Choice == *storeChoice(info[0])
			needsConsume := consumeFallback && old.FallbackAttempt != "" && !old.FallbackConsumed
			if old.Error == "" && old.URL == prepared && old.Target != nil && *old.Target == t && time.Since(old.At) < time.Hour && sameChoice && !needsConsume && !old.FallbackUnconfirmed {
				u.mu.Unlock()
				return nil
			}
		}
		p := &preparedStream{URL: prepared, At: time.Now(), Target: &t, done: make(chan struct{})}
		if old != nil {
			// Keep the one-shot fallback reservation when a prepared/ready record
			// replaces the failed primary record.
			p.Own = old.Own && old.URL == prepared
			p.FallbackAttempt = old.FallbackAttempt
			p.FallbackConsumed = old.FallbackConsumed
			p.FallbackUnconfirmed = old.FallbackUnconfirmed
		}
		if consumeFallback && p.FallbackAttempt != "" {
			p.FallbackConsumed = true
		}
		if len(info) > 0 {
			p.Choice = storeChoice(info[0])
		}
		// Listing ready copies must not fill the in-flight preparation cache.
		// Replace completed records instead of mutating values other requests read.
		// Register the record while its write runs so a concurrent prepare waits
		// for the saved answer; a listing-only copy is dropped again below.
		registered := u.streams != nil
		if registered {
			u.streams[id] = p
		}
		pending := u.queueRecordLocked(id, p)
		shouldPrune := u.lastPrune.IsZero() || time.Since(u.lastPrune) >= stateRecordPruneInterval
		if shouldPrune {
			u.lastPrune = time.Now()
		}
		u.mu.Unlock()
		writeErr := u.writeRecord(pending)
		u.mu.Lock()
		failed := u.reconcileReadyChoiceWriteLocked(id, p, old, resident, registered, writeErr)
		close(p.done)
		u.mu.Unlock()
		if failed {
			return writeErr
		}
		if shouldPrune {
			u.pruneExpiredStateRecords()
		}
		return writeErr
	}
}

// reconcileReadyChoiceWriteLocked keeps the cached binding aligned with the
// record that is visible on disk. A post-rename directory-sync failure has
// already committed the replacement, so rolling back memory would make a
// restart disagree with the running process. Caller holds u.mu.
func (u *usenetService) reconcileReadyChoiceWriteLocked(id string, p, old *preparedStream, resident, registered bool, writeErr error) bool {
	if writeErr == nil {
		p.FallbackUnconfirmed = false
	}
	if writeErr != nil && !replacementCommitted(writeErr) {
		if registered && u.streams[id] == p {
			if resident && old != nil {
				u.streams[id] = old
			} else {
				delete(u.streams, id)
			}
		}
		p.Error = writeErr.Error()
		return true
	}
	if registered && !resident && u.streams[id] == p {
		delete(u.streams, id)
	}
	return false
}

func expiredPreparedRecord(path string, cutoff time.Time) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var p preparedStream
	if json.Unmarshal(raw, &p) != nil || (p.URL == "" && p.Error == "") || !p.At.Before(cutoff) {
		return false
	}
	return true
}

// removeExpiredRecord deletes a pruned record under the ordered-writer I/O lock
// and revalidates it there, so a concurrent replacement that became visible
// after the directory scan is never removed.
func (u *usenetService) removeExpiredRecord(id string, marker chan struct{}, cutoff time.Time) {
	u.bumpRecordEpoch(id)
	path := u.recordPath(id)
	_, _ = u.recordFileWriter.removeRecordIf(id, func() (bool, error) {
		if !expiredPreparedRecord(path, cutoff) {
			return false, nil
		}
		if err := os.Remove(path); err != nil {
			if os.IsNotExist(err) {
				return true, nil
			}
			return false, err
		}
		return true, nil
	})
	u.mu.Lock()
	delete(u.recordRemoving, id)
	close(marker)
	u.mu.Unlock()
}

// pruneExpiredStateRecords removes stale per-choice UUID files from
// UsenetStateDir at runtime so long-lived processes do not grow unbounded.
// Removal uses the same record-removal markers and ordered writer as active
// records so pruning cannot race a concurrent preparation or ready-choice save.
func (u *usenetService) pruneExpiredStateRecords() {
	if u == nil || u.a == nil || u.a.cfg.UsenetStateDir == "" {
		return
	}
	entries, err := os.ReadDir(u.a.cfg.UsenetStateDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !releaseIDPattern.MatchString(id) {
			continue
		}
		fi, err := entry.Info()
		if err != nil || !fi.ModTime().Before(cutoff) {
			continue
		}
		targetPath := filepath.Join(u.a.cfg.UsenetStateDir, entry.Name())
		if !expiredPreparedRecord(targetPath, cutoff) {
			continue
		}
		u.mu.Lock()
		if u.streams[id] != nil || u.fallbackPending[id] != nil {
			u.mu.Unlock()
			continue
		}
		marker, ok := u.beginRecordRemovalLocked(id)
		u.mu.Unlock()
		if !ok {
			continue
		}
		u.removeExpiredRecord(id, marker, cutoff)
	}
}
