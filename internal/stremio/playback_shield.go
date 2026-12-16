package stremio

import (
	"context"
	"net/http"
	"strings"
	"time"
)

// PlaybackShieldStatus describes the live Playback Shield state: when enabled
// and at least one viewer is actively watching, background work that competes
// for AltMount, disk or CPU (premeasure, explore measuring and catalog
// rebuilds) waits, and speculative per-list measurements slow down.
type PlaybackShieldStatus struct {
	Enabled     bool `json:"enabled"`
	Active      bool `json:"active"`
	LiveStreams int  `json:"live_streams"`
}

const (
	// MaxViewerConcurrentStreams is the upper bound for a viewer's stream limit
	// (0 means unlimited).
	MaxViewerConcurrentStreams = 5

	terminatedCooldown = 2 * time.Minute

	// playbackShieldGrace keeps background work paused briefly after the last
	// stream stops, so switching episodes or a short reconnect does not make
	// background work start and stop repeatedly.
	playbackShieldGrace = 15 * time.Second
	// playbackShieldPoll is how often waiting background work checks whether
	// playback has stopped or the shield was turned off.
	playbackShieldPoll = 5 * time.Second
)

// ValidMaxConcurrentStreams reports whether limit is valid (0 = unlimited, or 1..5).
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
		if session.isMessage() {
			continue
		}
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

// playbackShieldGate is what background work asks before touching the mount,
// disk or CPU. The running addon uses trackerShield; tests use a fake.
type playbackShieldGate interface {
	// wait pauses while anyone is streaming and until grace has passed since
	// the last stream stopped. It returns false when ctx ends or until expires
	// first.
	wait(ctx context.Context, until time.Time) bool
	status() PlaybackShieldStatus
}

// trackerShield is the production playbackShieldGate. Its dependencies are
// functions and a clock so the gating rules can be unit-tested with fakes.
type trackerShield struct {
	liveStreams func() int
	enabled     func() bool
	now         func() time.Time
	sleep       func(context.Context, time.Duration) bool
	grace       time.Duration
	poll        time.Duration
}

func newTrackerShield(tracker *playbackTracker) *trackerShield {
	return &trackerShield{
		liveStreams: tracker.liveCount,
		enabled:     func() bool { return !tracker.shieldDisabled.Load() },
		now:         func() time.Time { return tracker.now() },
		sleep:       tracker.waitForShieldChange,
		grace:       playbackShieldGrace,
		poll:        playbackShieldPoll,
	}
}

func (s *trackerShield) status() PlaybackShieldStatus {
	enabled := s.enabled()
	live := s.liveStreams()
	return PlaybackShieldStatus{Enabled: enabled, Active: enabled && live > 0, LiveStreams: live}
}

func (s *trackerShield) wait(ctx context.Context, until time.Time) bool {
	paused := false
	var quietSince time.Time
	for {
		if ctx.Err() != nil {
			return false
		}
		now := s.now()
		if !until.IsZero() && now.After(until) {
			return false
		}
		if !s.enabled() {
			return true
		}
		live := s.liveStreams()
		if live == 0 {
			if !paused {
				return true
			}
			if quietSince.IsZero() {
				quietSince = now
			}
			if now.Sub(quietSince) >= s.grace {
				return true
			}
		} else {
			paused = true
			quietSince = time.Time{}
		}
		pauseFor := s.poll
		if pauseFor <= 0 {
			pauseFor = time.Second
		}
		if !until.IsZero() {
			if left := until.Sub(now); left < pauseFor {
				pauseFor = left
			}
		}
		if paused && live == 0 {
			if left := s.grace - now.Sub(quietSince); left < pauseFor {
				pauseFor = left
			}
		}
		if pauseFor <= 0 {
			return false
		}
		if !s.sleep(ctx, pauseFor) {
			return false
		}
	}
}

// waitForShieldChange waits up to d, waking early when the live stream count
// reaches zero or owners turn the shield off.
func (tracker *playbackTracker) waitForShieldChange(ctx context.Context, d time.Duration) bool {
	tracker.mu.Lock()
	if tracker.idleWait == nil {
		tracker.idleWait = make(chan struct{})
	}
	wake := tracker.idleWait
	tracker.mu.Unlock()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return true
	case <-timer.C:
		return true
	}
}

func (tracker *playbackTracker) shieldStatus() PlaybackShieldStatus {
	if tracker == nil {
		return PlaybackShieldStatus{Enabled: !strings.EqualFold(getenv("PLAYBACK_SHIELD"), "off")}
	}
	if tracker.shield != nil {
		return tracker.shield.status()
	}
	enabled := !tracker.shieldDisabled.Load()
	live := tracker.liveCount()
	return PlaybackShieldStatus{
		Enabled:     enabled,
		Active:      enabled && live > 0,
		LiveStreams: live,
	}
}

func (a *addon) playbackShieldGate() playbackShieldGate {
	if a == nil || a.playback == nil {
		return nil
	}
	if a.playback.shield != nil {
		return a.playback.shield
	}
	return newTrackerShield(a.playback)
}

func (a *addon) playbackShieldActive() bool {
	gate := a.playbackShieldGate()
	return gate != nil && gate.status().Active
}

// waitForPlaybackShield pauses background work while anyone is streaming and
// for a short grace period after the last stream stops. It resumes
// automatically, and returns false only if ctx or until ends first.
func (a *addon) waitForPlaybackShield(ctx context.Context, until time.Time) bool {
	gate := a.playbackShieldGate()
	if gate == nil {
		return ctx.Err() == nil && (until.IsZero() || !time.Now().After(until))
	}
	return gate.wait(ctx, until)
}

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

// allowsLocked reports whether viewer is allowed to start or continue
// streaming key under their MaxConcurrentStreams limit (0 = unlimited).
// Range requests on an already active stream and switching to another episode
// of the same show from the same address are never blocked.
func (tracker *playbackTracker) allowsLocked(now time.Time, viewer requestViewer, key string, info playbackInfo, r *http.Request) bool {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return true
	}
	if existing := tracker.sessions[key]; existing != nil && !existing.isMessage() {
		info = fillPlaybackInfoFromSession(info, existing.PlaybackSession)
	}
	incoming := PlaybackSession{
		ID:       key,
		ViewerID: viewer.ID, Viewer: viewer.Name,
		Profile: viewer.Profile,
		Kind:    info.Kind,
		Title:   info.Title,
		IMDb:    info.IMDb,
		Season:  info.Season,
		Episode: info.Episode,
		Address: clientAddress(r),
	}
	_, blocked := tracker.incomingBlockedLocked(now, viewer, incoming)
	return !blocked
}

// incomingBlockedLocked returns the number of distinct active watches the
// viewer has for other screens and whether incoming exceeds the limit.
func (tracker *playbackTracker) incomingBlockedLocked(now time.Time, viewer requestViewer, incoming PlaybackSession) (int, bool) {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return 0, false
	}
	incomingWatch := playbackWatchKey(incoming)
	activeWatches := map[playbackGroupKey]struct{}{}
	for _, s := range tracker.sessions {
		if s.isMessage() || !s.belongsTo(viewer.ID, viewer.Name) {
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
			return 0, false
		}
		activeWatches[watchKey] = struct{}{}
	}
	count := len(activeWatches)
	return count, count >= viewer.MaxConcurrentStreams
}

func (tracker *playbackTracker) activeWatchCountLocked(now time.Time, viewer requestViewer, incoming *PlaybackSession) int {
	if tracker == nil || viewer.Name == "" {
		return 0
	}
	activeWatches := map[playbackGroupKey]struct{}{}
	for _, s := range tracker.sessions {
		if s.isMessage() || !s.belongsTo(viewer.ID, viewer.Name) {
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
			if incoming != nil && s.Address == incoming.Address && sameShow(s.PlaybackSession, *incoming) {
				continue
			}
		}
		activeWatches[playbackWatchKey(s.PlaybackSession)] = struct{}{}
	}
	return len(activeWatches)
}
