package stremio

import (
	"strings"
	"time"
)

// expireLocked moves sessions nobody read for playbackEndAfter (or
// playbackEOFEndAfter once end credits are reached) to the history; short
// looks at a file are dropped.
func (tracker *playbackTracker) expireLocked(now time.Time) historyWrite {
	for k, until := range tracker.terminatedUntil {
		if !now.Before(until) {
			delete(tracker.terminatedUntil, k)
			delete(tracker.terminatedOwners, k)
		}
	}
	var expired []PlaybackSession
	for key, session := range tracker.sessions {
		if session.open > 0 {
			continue
		}
		limit := playbackEndAfter
		if session.SizeBytes >= 16<<20 && session.PositionBytes >= session.SizeBytes*94/100 {
			limit = playbackEOFEndAfter
		}
		if now.Sub(session.LastActivity) < limit {
			continue
		}
		delete(tracker.sessions, key)
		if session.isMessage() || session.BytesSent < playbackMinimumBytes {
			continue
		}
		ended := session.LastActivity
		finished := session.PlaybackSession
		finished.EndedAt, finished.State, finished.BitsPerSecond = &ended, "stopped", 0
		expired = append(expired, finished)
	}
	if len(expired) > 0 {
		sortFinishedSessions(expired)
		for _, finished := range expired {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
	}
	tracker.notifyIdleLocked(now)
	return tracker.queueHistoryLocked(now)
}

// renameViewer moves a person's live and finished playback to their new
// name, so a renamed person keeps one history. It returns how many history
// rows changed.
func (tracker *playbackTracker) renameViewer(viewerID, oldName, newName string) int {
	oldName = strings.TrimSpace(oldName)
	if tracker == nil || oldName == "" || newName == "" {
		return 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	changed := 0
	var write historyWrite
	for i := range tracker.history {
		if tracker.history[i].belongsTo(viewerID, oldName) && tracker.history[i].Viewer != newName {
			tracker.history[i].Viewer = newName
			changed++
		}
	}
	for _, session := range tracker.sessions {
		if session.belongsTo(viewerID, oldName) {
			session.Viewer = newName
		}
	}
	tracker.renameSharingLocked(viewerID, oldName, newName)
	if changed > 0 {
		if tracker.backend != nil {
			tracker.writer.enqueue(playbackPersistOp{viewerID: viewerID, renameOld: oldName, renameNew: newName})
		} else {
			tracker.dirty = true
		}
	}
	if tracker.backend == nil {
		write = tracker.queueHistoryLocked(now)
	}
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	return changed
}
