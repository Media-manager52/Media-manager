package stremio

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

func (u *usenetService) recordPath(id string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, id+".json")
}

// recordWrite is a snapshot of one choice record captured under u.mu so the
// JSON encoding and disk write happen after the lock is released.
type recordWrite struct {
	id      string
	version uint64
	record  preparedStream
}

// clonePreparedStream copies the record header; Target and Choice point at
// immutable values, so moving the pointers to a new record is safe.
func clonePreparedStream(p preparedStream) preparedStream {
	record := p
	if p.Target != nil {
		targetCopy := *p.Target
		record.Target = &targetCopy
	}
	if p.Choice != nil {
		choiceCopy := *p.Choice
		record.Choice = &choiceCopy
	}
	return record
}

// beginRecordReadLocked registers a disk reader so a concurrent mutation can
// invalidate its snapshot. The entry exists only while at least one read is in
// flight. Caller holds u.mu.
func (u *usenetService) beginRecordReadLocked(id string) recordReadToken {
	if u.recordEpochs == nil {
		u.recordEpochs = map[string]*recordEpochState{}
	}
	state := u.recordEpochs[id]
	if state == nil {
		state = &recordEpochState{}
		u.recordEpochs[id] = state
	}
	state.readers++
	return recordReadToken{state: state, epoch: state.generation}
}

// finishRecordReadLocked releases a read registration and reports whether the
// record still has the generation observed when the read began. Caller holds u.mu.
func (u *usenetService) finishRecordReadLocked(id string, read recordReadToken) bool {
	current := read.state.generation == read.epoch
	read.state.readers--
	if read.state.readers == 0 && u.recordEpochs[id] == read.state {
		delete(u.recordEpochs, id)
	}
	return current
}

func (u *usenetService) bumpRecordEpochLocked(id string) {
	if state := u.recordEpochs[id]; state != nil {
		state.generation++
	}
}

func (u *usenetService) bumpRecordEpoch(id string) {
	u.mu.Lock()
	u.bumpRecordEpochLocked(id)
	u.mu.Unlock()
}

// queueRecordLocked snapshots p for writing after u.mu is unlocked.
func (u *usenetService) queueRecordLocked(id string, p *preparedStream) recordWrite {
	u.recordFileVersion++
	u.bumpRecordEpochLocked(id)
	u.recordFileWriter.reserve(id, u.recordFileVersion)
	return recordWrite{id: id, version: u.recordFileVersion, record: clonePreparedStream(*p)}
}

func (u *usenetService) writeRecordFile(id string, p *preparedStream) error {
	if err := os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
		return err
	}
	return writeJSONState(u.recordPath(id), p, 0o600)
}

// writeRecord persists a captured record. It must be called without u.mu;
// ordered versions keep an older snapshot from overwriting a newer one.
func (u *usenetService) writeRecord(w recordWrite) error {
	if w.version == 0 {
		return nil
	}
	return u.recordFileWriter.complete(w.id, w.version, func() error {
		return u.writeRecordFile(w.id, &w.record)
	})
}

func (u *usenetService) removeRecord(id string) error {
	u.bumpRecordEpoch(id)
	return u.recordFileWriter.removeRecord(id, func() error {
		return os.Remove(u.recordPath(id))
	})
}

// beginRecordRemovalLocked marks id as being removed from disk so a concurrent
// preparation waits instead of reading the old record back.
func (u *usenetService) beginRecordRemovalLocked(id string) (chan struct{}, bool) {
	if _, busy := u.recordRemoving[id]; busy {
		return nil, false
	}
	if u.recordRemoving == nil {
		u.recordRemoving = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	u.recordRemoving[id] = ch
	return ch, true
}

func (u *usenetService) finishRecordRemoval(id string, ch chan struct{}) {
	_ = u.removeRecord(id)
	u.mu.Lock()
	delete(u.recordRemoving, id)
	close(ch)
	u.mu.Unlock()
}

// lockRecordIdle acquires u.mu only when no record removal or fallback
// reservation write for id is in progress. Callers keep the lock while
// registering a new record so neither can start between the check and the
// replacement, and a pending reservation cannot be copied before it is durable.
func (u *usenetService) lockRecordIdle(id string) {
	for {
		u.mu.Lock()
		removing := u.recordRemoving[id]
		fallback := u.fallbackPending[id]
		if removing == nil && fallback == nil {
			return
		}
		u.mu.Unlock()
		if removing != nil {
			<-removing
		} else {
			<-fallback
		}
	}
}

func (u *usenetService) waitRecordRemoval(ctx context.Context, id string) error {
	for {
		u.mu.Lock()
		ch := u.recordRemoving[id]
		u.mu.Unlock()
		if ch == nil {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// expirePreparedRecords drops old finished preparations under the lock and
// removes their files outside it. A removal marker keeps a concurrent request
// from reading the record while its file is being deleted.
func (u *usenetService) expirePreparedRecords() {
	type removal struct {
		id string
		ch chan struct{}
	}
	var removals []removal
	u.mu.Lock()
	for key, cached := range u.streams {
		if time.Since(cached.At) <= 24*time.Hour || u.fallbackPending[key] != nil || cached.FallbackUnconfirmed {
			continue
		}
		select {
		case <-cached.done:
			if ch, ok := u.beginRecordRemovalLocked(key); ok {
				delete(u.streams, key)
				removals = append(removals, removal{id: key, ch: ch})
			}
		default:
		}
	}
	u.mu.Unlock()
	for _, item := range removals {
		u.finishRecordRemoval(item.id, item.ch)
	}
}

func (u *usenetService) save(id string, p *preparedStream) error {
	return u.recordFileWriter.serialized(func() error {
		return u.writeRecordFile(id, p)
	})
}
