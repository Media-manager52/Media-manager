package stremio

import (
	"context"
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
