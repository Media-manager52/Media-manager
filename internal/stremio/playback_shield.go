package stremio

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// PlaybackShieldStatus describes the live QoS Playback Shield state: when
// enabled and at least one viewer is actively watching, background premeasure
// sweeps yield and speculative per-list ffprobe/preparation bursts throttle.
type PlaybackShieldStatus struct {
	Enabled     bool `json:"enabled"`
	Active      bool `json:"active"`
	LiveStreams int  `json:"live_streams"`
}

const (
	// MaxViewerConcurrentStreams is the upper bound for a viewer's stream limit
	// (0 means unlimited).
	MaxViewerConcurrentStreams = 20

	terminatedCooldown = 2 * time.Minute
)

var playbackShieldPoll = 5 * time.Second

// ValidMaxConcurrentStreams reports whether limit is valid (0 = unlimited, or 1..20).
func ValidMaxConcurrentStreams(limit int) bool {
	return limit >= 0 && limit <= MaxViewerConcurrentStreams
}

// liveCountLocked returns the number of distinct active watches right now
// (open transfers or recently active burst-buffered streams).
func (tracker *playbackTracker) liveCountLocked(now time.Time) int {
	if tracker == nil {
		return 0
	}
	seen := make(map[playbackGroupKey]struct{}, len(tracker.sessions))
	for _, session := range tracker.sessions {
		if session.open > 0 {
			seen[playbackWatchKey(session.PlaybackSession)] = struct{}{}
			continue
		}
		if session.BytesSent < playbackMinimumBytes {
			continue
		}
		idle := now.Sub(session.LastActivity)
		nearEOF := session.SizeBytes >= 16<<20 && session.PositionBytes >= session.SizeBytes*96/100
		if idle < playbackPlayingGrace && !(nearEOF && idle >= 20*time.Second) {
			seen[playbackWatchKey(session.PlaybackSession)] = struct{}{}
		}
	}
	return len(seen)
}

func (tracker *playbackTracker) liveCount() int {
	if tracker == nil {
		return 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	count := tracker.liveCountLocked(now)
	tracker.mu.Unlock()
	return count
}

func (tracker *playbackTracker) notifyIdleLocked(now time.Time) {
	if tracker.idleWait != nil && tracker.liveCountLocked(now) == 0 {
		close(tracker.idleWait)
		tracker.idleWait = nil
	}
}

func (tracker *playbackTracker) shieldStatus() PlaybackShieldStatus {
	if tracker == nil {
		return PlaybackShieldStatus{Enabled: !strings.EqualFold(getenv("PLAYBACK_SHIELD"), "off")}
	}
	enabled := !tracker.shieldDisabled
	live := tracker.liveCount()
	return PlaybackShieldStatus{
		Enabled:     enabled,
		Active:      enabled && live > 0,
		LiveStreams: live,
	}
}

func (a *addon) playbackShieldStreams() int {
	if a == nil || a.playback == nil || a.playback.shieldDisabled {
		return 0
	}
	return a.playback.liveCount()
}

func (a *addon) playbackShieldActive() bool {
	return a.playbackShieldStreams() > 0
}

// waitForPlaybackShield pauses background premeasure work while at least
// threshold live streams are active, waking immediately once playback ends or
// when ctx / until expires. Returns false if work should stop.
func (a *addon) waitForPlaybackShield(ctx context.Context, until time.Time, threshold int) bool {
	if a == nil || a.playback == nil || a.playback.shieldDisabled || threshold <= 0 {
		return ctx.Err() == nil && (until.IsZero() || !time.Now().After(until))
	}
	for {
		if ctx.Err() != nil {
			return false
		}
		if !until.IsZero() && time.Now().After(until) {
			return false
		}
		a.playback.mu.Lock()
		live := a.playback.liveCountLocked(a.playback.now())
		if live < threshold {
			a.playback.mu.Unlock()
			return true
		}
		if a.playback.idleWait == nil {
			a.playback.idleWait = make(chan struct{})
		}
		waitCh := a.playback.idleWait
		a.playback.mu.Unlock()

		wait := playbackShieldPoll
		if !until.IsZero() {
			if left := time.Until(until); left < wait {
				wait = max(left, time.Millisecond)
			}
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-waitCh:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// isTerminated reports whether session key was recently terminated by the admin.
func (tracker *playbackTracker) isTerminated(key string) bool {
	if tracker == nil || key == "" {
		return false
	}
	now := tracker.now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	until, ok := tracker.terminatedUntil[key]
	if !ok {
		return false
	}
	if !now.Before(until) {
		delete(tracker.terminatedUntil, key)
		return false
	}
	return true
}

// registerCancel binds an active HTTP request's cancel func to session key so
// TerminatePlayback can immediately abort live TCP transfers.
func (tracker *playbackTracker) registerCancel(key string, cancel context.CancelFunc) func() {
	if tracker == nil || cancel == nil {
		return func() {}
	}
	tracker.mu.Lock()
	if tracker.cancels == nil {
		tracker.cancels = map[string]map[uint64]context.CancelFunc{}
	}
	tracker.nextCancelID++
	id := tracker.nextCancelID
	if tracker.cancels[key] == nil {
		tracker.cancels[key] = map[uint64]context.CancelFunc{}
	}
	tracker.cancels[key][id] = cancel
	tracker.mu.Unlock()
	return func() {
		tracker.mu.Lock()
		if group := tracker.cancels[key]; group != nil {
			delete(group, id)
			if len(group) == 0 {
				delete(tracker.cancels, key)
			}
		}
		tracker.mu.Unlock()
	}
}

// terminate cancels every active transfer belonging to sessionID (and any
// concurrent stream in its merged live watch group), sets a brief reconnect
// cooldown, and retires eligible sessions to history as terminated_by_admin.
func (tracker *playbackTracker) terminate(sessionID string) (bool, int) {
	if tracker == nil || strings.TrimSpace(sessionID) == "" {
		return false, 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	tracker.expireLocked(now)

	target, ok := tracker.sessions[sessionID]
	if !ok {
		ops := tracker.takePendingOpsLocked()
		tracker.mu.Unlock()
		tracker.dispatchOps(ops)
		return false, 0
	}
	targetWatch := playbackWatchKey(target.PlaybackSession)
	var keys []string
	for k, s := range tracker.sessions {
		if k == sessionID || playbackWatchKey(s.PlaybackSession) == targetWatch {
			keys = append(keys, k)
		}
	}
	if tracker.terminatedUntil == nil {
		tracker.terminatedUntil = map[string]time.Time{}
	}
	var toCancel []context.CancelFunc
	var retired []PlaybackSession
	for _, k := range keys {
		tracker.terminatedUntil[k] = now.Add(terminatedCooldown)
		if group := tracker.cancels[k]; group != nil {
			for _, fn := range group {
				toCancel = append(toCancel, fn)
			}
			delete(tracker.cancels, k)
		}
		if s := tracker.sessions[k]; s != nil {
			delete(tracker.sessions, k)
			if s.BytesSent >= playbackMinimumBytes {
				ended := now
				finished := s.PlaybackSession
				finished.EndedAt, finished.State, finished.BitsPerSecond, finished.FailureCode = &ended, "stopped", 0, "terminated_by_admin"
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
		tracker.pruneAndSaveHistoryLocked(now)
	}
	tracker.notifyIdleLocked(now)
	ops := tracker.takePendingOpsLocked()
	tracker.mu.Unlock()

	for _, fn := range toCancel {
		fn()
	}
	tracker.dispatchOps(ops)
	return true, len(toCancel)
}

// checkConcurrentLimit reports whether viewer is allowed to start or continue
// streaming key under their MaxConcurrentStreams limit (0 = unlimited).
// Range requests on an already active stream and switching to another episode
// of the same show from the same address are never blocked.
func (tracker *playbackTracker) checkConcurrentLimit(viewer requestViewer, key string, info playbackInfo, r *http.Request) bool {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return true
	}
	now := tracker.now()
	incoming := PlaybackSession{
		ID:      key,
		Viewer:  viewer.Name,
		Profile: viewer.Profile,
		Kind:    info.Kind,
		Title:   info.Title,
		IMDb:    info.IMDb,
		Season:  info.Season,
		Episode: info.Episode,
		Address: clientAddress(r),
	}
	incomingWatch := playbackWatchKey(incoming)

	tracker.mu.Lock()
	tracker.loadLocked()
	tracker.expireLocked(now)

	// Range seeks on an already open/live session are always allowed.
	if _, exists := tracker.sessions[key]; exists {
		ops := tracker.takePendingOpsLocked()
		tracker.mu.Unlock()
		tracker.dispatchOps(ops)
		return true
	}

	activeWatches := map[playbackGroupKey]struct{}{}
	for _, s := range tracker.sessions {
		if !strings.EqualFold(s.Viewer, viewer.Name) {
			continue
		}
		if s.open == 0 {
			if s.BytesSent < playbackMinimumBytes {
				continue
			}
			idle := now.Sub(s.LastActivity)
			nearEOF := s.SizeBytes >= 16<<20 && s.PositionBytes >= s.SizeBytes*96/100
			if idle >= playbackPlayingGrace || (nearEOF && idle >= 20*time.Second) {
				continue
			}
			// Switching to the next episode of the same show on the same device
			// immediately supersedes the previous closed episode.
			if s.Address == incoming.Address && sameShow(s.PlaybackSession, incoming) {
				continue
			}
		}
		watchKey := playbackWatchKey(s.PlaybackSession)
		if watchKey == incomingWatch {
			continue
		}
		activeWatches[watchKey] = struct{}{}
	}
	allowed := len(activeWatches) < viewer.MaxConcurrentStreams
	ops := tracker.takePendingOpsLocked()
	tracker.mu.Unlock()
	tracker.dispatchOps(ops)
	return allowed
}
