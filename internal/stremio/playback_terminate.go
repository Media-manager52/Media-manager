package stremio

import (
	"context"
	"strings"
	"time"
)

// registerCancelLocked binds an active HTTP request's cancel func to session key so
// TerminatePlayback can immediately abort live TCP transfers.
func (tracker *playbackTracker) registerCancelLocked(key string, cancel context.CancelFunc) func() {
	if tracker == nil || cancel == nil {
		return func() {}
	}
	if tracker.cancels == nil {
		tracker.cancels = map[string]map[uint64]context.CancelFunc{}
	}
	tracker.nextCancelID++
	id := tracker.nextCancelID
	if tracker.cancels[key] == nil {
		tracker.cancels[key] = map[uint64]context.CancelFunc{}
	}
	tracker.cancels[key][id] = cancel
	return func() {
		if group := tracker.cancels[key]; group != nil {
			delete(group, id)
			if len(group) == 0 {
				delete(tracker.cancels, key)
			}
		}
	}
}

// terminate cancels every active transfer belonging to sessionID (and any
// concurrent stream in its merged live watch group), sets a brief reconnect
// cooldown, and retires eligible sessions to history as terminated_by_admin.
func (tracker *playbackTracker) terminate(sessionID string) (bool, int) {
	return tracker.terminateScoped(sessionID, "", "", false, "terminated_by_admin")
}

// terminateOwn cancels active transfers for sessionID only when the live
// session belongs to viewer. Stopping an already-ended stream of the same
// viewer is an idempotent success. Another person's session id is refused
// untouched.
func (tracker *playbackTracker) terminateOwn(viewer Viewer, sessionID string) (bool, int) {
	if viewer.ID == "" && viewer.Name == "" {
		return false, 0
	}
	if found, cancelled := tracker.terminateScoped(sessionID, viewer.ID, viewer.Name, true, ""); found {
		return true, cancelled
	}
	return tracker.endedOwn(viewer, sessionID), 0
}

// endedOwn reports whether sessionID is a finished stream owned by viewer.
func (tracker *playbackTracker) endedOwn(viewer Viewer, sessionID string) bool {
	if tracker == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	found := false
	for _, past := range tracker.history {
		if past.ID == sessionID && past.belongsTo(viewer.ID, viewer.Name) {
			found = true
			break
		}
	}
	if !found {
		if owner, ok := tracker.terminatedOwners[sessionID]; ok && owner.matches(viewer) {
			found = true
		}
	}
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	return found
}

func (tracker *playbackTracker) terminateScoped(sessionID, viewerID, viewerName string, scoped bool, failureCode string) (bool, int) {
	if tracker == nil || strings.TrimSpace(sessionID) == "" {
		return false, 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)

	target, ok := tracker.sessions[sessionID]
	if !ok || (scoped && (target.isMessage() || !target.belongsTo(viewerID, viewerName))) {
		tracker.mu.Unlock()
		tracker.writeHistory(write)
		return false, 0
	}
	targetWatch := playbackWatchKey(target.PlaybackSession)
	var keys []string
	for k, s := range tracker.sessions {
		if scoped && (s.isMessage() || !s.belongsTo(viewerID, viewerName)) {
			continue
		}
		if k == sessionID || playbackWatchKey(s.PlaybackSession) == targetWatch {
			keys = append(keys, k)
		}
	}
	if tracker.terminatedUntil == nil {
		tracker.terminatedUntil = map[string]time.Time{}
	}
	var toCancel []context.CancelFunc
	var retired []PlaybackSession
	if scoped && tracker.terminatedOwners == nil {
		tracker.terminatedOwners = map[string]terminatedOwner{}
	}
	for _, k := range keys {
		tracker.terminatedUntil[k] = now.Add(terminatedCooldown)
		if scoped {
			tracker.terminatedOwners[k] = terminatedOwner{id: viewerID, name: viewerName}
		}
		if group := tracker.cancels[k]; group != nil {
			for _, fn := range group {
				toCancel = append(toCancel, fn)
			}
			delete(tracker.cancels, k)
		}
		if s := tracker.sessions[k]; s != nil {
			delete(tracker.sessions, k)
			if !s.isMessage() && s.BytesSent >= playbackMinimumBytes {
				ended := now
				finished := s.PlaybackSession
				finished.EndedAt, finished.State, finished.BitsPerSecond, finished.FailureCode = &ended, "stopped", 0, failureCode
				retired = append(retired, finished)
			}
		}
	}
	if len(retired) > 0 {
		sortFinishedSessions(retired)
		for _, finished := range retired {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
		write = tracker.queueHistoryLocked(now)
	}
	tracker.notifyIdleLocked(now)
	tracker.mu.Unlock()
	tracker.writeHistory(write)

	for _, fn := range toCancel {
		fn()
	}
	return true, len(toCancel)
}
