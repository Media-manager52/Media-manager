package stremio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrPlaybackHistoryWriteUnconfirmed reports that a snapshot write failed or
// committed without a confirmed directory sync, while an asynchronous retry
// can still make the deletion durable later.
var ErrPlaybackHistoryWriteUnconfirmed = errors.New("playback history deletion is pending")

// historyWrite is a finished-history snapshot captured under tracker.mu. The
// caller writes it after unlocking so JSON encoding and disk I/O never run
// while the playback lock is held.
type historyWrite struct {
	version uint64
	history []PlaybackSession
	loadErr error
}

// queueHistoryLocked prunes finished history and returns a snapshot for the
// caller to write after unlocking. With a backend the prune is queued as usual
// and no file snapshot is returned.
func (tracker *playbackTracker) queueHistoryLocked(now time.Time) historyWrite {
	if !tracker.dirty {
		return historyWrite{}
	}
	pruned := false
	keep := tracker.history[:0]
	for _, session := range tracker.history {
		if now.Sub(session.StartedAt) <= playbackHistoryKeep && len(keep) < playbackHistoryMax {
			keep = append(keep, session)
		} else {
			pruned = true
		}
	}
	tracker.history = keep
	if tracker.loadErr != nil {
		// Keep the tracker dirty so recovered history is merged and persisted
		// later, while still bounding the retained in-memory sessions.
		return historyWrite{loadErr: tracker.loadErr}
	}
	if tracker.backend != nil {
		tracker.dirty = false
		if pruned {
			keepAfter := now.Add(-playbackHistoryKeep)
			tracker.writer.enqueue(playbackPersistOp{pruneAt: &keepAfter})
		}
		return historyWrite{}
	}
	tracker.dirty = false
	if tracker.path == "" {
		return historyWrite{}
	}
	tracker.historyVersion++
	return historyWrite{version: tracker.historyVersion, history: append([]PlaybackSession(nil), tracker.history...)}
}

// writeHistory saves a snapshot outside tracker.mu. Ordered versions make
// sure an older snapshot can never overwrite a newer one. A failed snapshot is
// scheduled for retry and its error is returned to callers that confirm a
// destructive operation.
func (tracker *playbackTracker) writeHistory(write historyWrite) error {
	return tracker.writeHistoryWith(write, tracker.historyWriter.write)
}

func (tracker *playbackTracker) writeHistoryConfirmed(write historyWrite) error {
	return tracker.writeHistoryWith(write, tracker.historyWriter.writeConfirmed)
}

// startHistoryWriteLocked launches the single in-flight snapshot writer and
// promotes the newest pending snapshot once it finishes. Caller must hold
// historyWriteMu.
func (tracker *playbackTracker) startHistoryWriteLocked(write historyWrite) {
	tracker.historyWriteActive = true
	tracker.historyWriteActiveVersion = write.version
	go func() {
		err := tracker.writeHistoryConfirmed(write)
		tracker.historyWriteMu.Lock()
		tracker.historyWriteActive = false
		tracker.historyWriteActiveVersion = 0
		tracker.historyWriteResultVersion = write.version
		tracker.historyWriteResultErr = err
		var next *historyWrite
		if pending := tracker.historyWritePending; pending != nil && pending.version > write.version {
			copy := *pending
			next = &copy
		}
		tracker.historyWritePending = nil
		if next != nil {
			tracker.startHistoryWriteLocked(*next)
		}
		if tracker.historyWriteChange != nil {
			close(tracker.historyWriteChange)
			tracker.historyWriteChange = make(chan struct{})
		}
		tracker.historyWriteMu.Unlock()
	}()
}

func (tracker *playbackTracker) writeHistoryConfirmedContext(ctx context.Context, write historyWrite) error {
	if write.version == 0 {
		return tracker.writeHistoryConfirmed(write)
	}
	// The snapshot belongs to a mutation already accepted in memory. Register
	// it before looking at ctx so a canceled confirmation wait can never lose
	// the write; cancellation only bounds how long the caller waits for it.
	tracker.historyWriteMu.Lock()
	if tracker.historyWriteResultVersion >= write.version {
		err := tracker.historyWriteResultErr
		tracker.historyWriteMu.Unlock()
		return err
	}
	if !tracker.historyWriteActive {
		tracker.startHistoryWriteLocked(write)
	} else if write.version > tracker.historyWriteActiveVersion &&
		(tracker.historyWritePending == nil || write.version > tracker.historyWritePending.version) {
		copy := write
		tracker.historyWritePending = &copy
	}
	if tracker.historyWriteChange == nil {
		tracker.historyWriteChange = make(chan struct{})
	}
	change := tracker.historyWriteChange
	tracker.historyWriteMu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-change:
			tracker.historyWriteMu.Lock()
			if tracker.historyWriteResultVersion >= write.version {
				err := tracker.historyWriteResultErr
				tracker.historyWriteMu.Unlock()
				return err
			}
			if tracker.historyWriteChange == nil {
				tracker.historyWriteChange = make(chan struct{})
			}
			change = tracker.historyWriteChange
			tracker.historyWriteMu.Unlock()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (tracker *playbackTracker) writeHistoryWith(write historyWrite, writeFn func(uint64, func() error) error) error {
	if write.version == 0 || write.loadErr != nil {
		return write.loadErr
	}
	save := func() error {
		if err := os.MkdirAll(filepath.Dir(tracker.path), 0o755); err != nil {
			return err
		}
		return writeJSONState(tracker.path, struct {
			Sessions []PlaybackSession `json:"sessions"`
		}{write.history}, 0o600)
	}
	err := writeFn(write.version, save)
	if err != nil {
		logf("playback-history snapshot failed: %v", err)
		tracker.historyRetrier.schedule(write.version, func() error { return tracker.historyWriter.write(write.version, save) })
		return errors.Join(err, ErrPlaybackHistoryWriteUnconfirmed)
	}
	return nil
}
