package stremio

import (
	"context"
	"sort"
)

// clearSharedHistory deletes finished history entries recorded on a shared
// profile link (Viewer == "") and reports whether the durable deletion also
// succeeded. The backend clear is always queued, even when no row remains in
// memory, so a retry after a failed database delete cannot become a false
// success.
func (tracker *playbackTracker) clearSharedHistory(ctx context.Context) (int, error) {
	if tracker == nil {
		return 0, nil
	}
	gate, ok := tracker.lockClearGate(ctx)
	if !ok {
		return 0, ctx.Err()
	}
	handedOff := false
	defer func() {
		if !handedOff {
			<-gate
		}
	}()
	if err := tracker.loadHistoryForClear(ctx); err != nil {
		return 0, err
	}
	now := tracker.now()
	if !tracker.lockContext(ctx) {
		return 0, ctx.Err()
	}
	kept := make([]PlaybackSession, 0, len(tracker.history))
	cleared := make([]PlaybackSession, 0, 1)
	removed := 0
	var write historyWrite
	for _, session := range tracker.history {
		if session.Viewer == "" {
			removed++
			cleared = append(cleared, session)
			continue
		}
		kept = append(kept, session)
	}
	backend := tracker.backend
	var clearDone <-chan error
	var clearErr error
	var clearResult chan error
	durableRemoved := 0
	if backend == nil {
		if removed > 0 {
			tracker.history = kept
		}
		// Always snapshot after a clear, even when no row remains in memory:
		// this lets a retry persist the cleared state after an earlier failed
		// snapshot without requiring yet another row to be removed.
		tracker.dirty = true
		write = tracker.queueHistoryLocked(now)
	} else {
		// Queue the deletion while holding the tracker lock so a session that
		// finishes afterwards can only queue its upsert behind this wipe. Only
		// hide the in-memory rows once the durable operation is accepted.
		clearDone, clearErr = tracker.writer.enqueueResult(playbackPersistOp{clearShr: true, clearRemoved: &durableRemoved})
		if clearErr == nil && removed > 0 {
			tracker.history = kept
		}
	}
	tracker.mu.Unlock()
	if backend == nil {
		return removed, tracker.writeHistoryConfirmedContext(ctx, write)
	}
	if clearErr != nil {
		return 0, clearErr
	}
	clearResult = make(chan error, 1)
	handedOff = true
	go func() {
		err := <-clearDone
		if err != nil {
			tracker.restoreSharedHistory(cleared)
		}
		clearResult <- err
		<-gate
	}()
	select {
	case err := <-clearResult:
		if err != nil {
			return removed, err
		}
		return durableRemoved, nil
	case <-ctx.Done():
		return removed, ctx.Err()
	}
}

// restoreSharedHistory puts rows back after a backend clear failed without
// overwriting sessions that finished while the clear was being attempted.
func (tracker *playbackTracker) restoreSharedHistory(cleared []PlaybackSession) {
	if len(cleared) == 0 {
		return
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	for _, session := range cleared {
		exists := false
		for _, existing := range tracker.history {
			if session.RecordID != "" && existing.RecordID == session.RecordID ||
				session.RecordID == "" && existing.RecordID == "" && existing.ID == session.ID && existing.StartedAt.Equal(session.StartedAt) {
				exists = true
				break
			}
		}
		if !exists {
			tracker.history = append(tracker.history, session)
		}
	}
	sort.SliceStable(tracker.history, func(i, j int) bool {
		return sessionEnd(tracker.history[i]).After(sessionEnd(tracker.history[j]))
	})
	tracker.dirty = true
	tracker.queueHistoryLocked(tracker.now())
}

// Flush writes any active or recently finished sessions meeting the minimum
// threshold to durable storage so a graceful restart does not lose them.
func (tracker *playbackTracker) flush() {
	if tracker == nil {
		return
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	var finishedList []PlaybackSession
	for key, session := range tracker.sessions {
		delete(tracker.sessions, key)
		if session.isMessage() || session.BytesSent < playbackMinimumBytes {
			continue
		}
		ended := session.LastActivity
		finished := session.PlaybackSession
		finished.EndedAt, finished.State, finished.BitsPerSecond = &ended, "stopped", 0
		finishedList = append(finishedList, finished)
	}
	if len(finishedList) > 0 {
		sortFinishedSessions(finishedList)
		for _, finished := range finishedList {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
	}
	write := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	if tracker.writer != nil {
		tracker.writer.close()
	}
	if tracker.sharing.writer != nil {
		tracker.sharing.writer.close()
	}
}
