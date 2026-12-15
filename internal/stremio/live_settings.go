package stremio

import (
	"errors"
	"regexp"
	"sync"
	"sync/atomic"
)

// Live settings: the few addon settings the owner changes on the website
// instead of in the server's .env files. They apply at once, without a
// restart. The .env values stay the defaults until something is saved.

// LiveSettings is what the website shows and saves.
type LiveSettings struct {
	// PlaybackShield pauses background measuring while people watch.
	PlaybackShield bool `json:"playback_shield"`
	// Profiles holds the per-profile settings ("main", "kids").
	Profiles map[string]ProfileLiveSettings `json:"profiles"`
}

// ProfileLiveSettings are one profile's live settings.
type ProfileLiveSettings struct {
	// MeasureOnOpen measures the top choices when a source list opens.
	MeasureOnOpen bool `json:"measure_on_open"`
	// PremeasureAt is the night run time HH:MM (Danish time); "" is off.
	PremeasureAt string `json:"premeasure_at"`
}

// ErrLiveSettingsInvalid is returned for a bad time or unknown profile.
var ErrLiveSettingsInvalid = errors.New("premeasure_at must be HH:MM or empty, and profiles main or kids")

var clockPattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// liveProfile is the mutable part of one addon's settings.
// A nil override means the .env value (a.cfg) applies.
type liveProfile struct {
	measureOnOpen atomic.Pointer[bool]
	mu            sync.Mutex
	premeasureAt  *string
	wake          chan struct{} // nudges the night scheduler after a change
}

func newLiveProfile() *liveProfile {
	return &liveProfile{wake: make(chan struct{}, 1)}
}

func (a *addon) measureOnOpen() bool {
	if a.live != nil {
		if override := a.live.measureOnOpen.Load(); override != nil {
			return *override
		}
	}
	return a.cfg.MeasureOnOpen
}

func (a *addon) premeasureAt() string {
	if a.live != nil {
		a.live.mu.Lock()
		defer a.live.mu.Unlock()
		if a.live.premeasureAt != nil {
			return *a.live.premeasureAt
		}
	}
	return a.cfg.PremeasureAt
}

// LiveSettings returns the settings in effect.
func (s *Server) LiveSettings() LiveSettings {
	settings := LiveSettings{PlaybackShield: s.tracker == nil || !s.tracker.shieldDisabled.Load(), Profiles: map[string]ProfileLiveSettings{}}
	for _, a := range s.profiles {
		if a != nil {
			settings.Profiles[a.profileID()] = ProfileLiveSettings{MeasureOnOpen: a.measureOnOpen(), PremeasureAt: a.premeasureAt()}
		}
	}
	return settings
}

// ApplyLiveSettings checks and applies settings at once. Profiles that are
// not given keep their settings.
func (s *Server) ApplyLiveSettings(settings LiveSettings) error {
	byID := map[string]*addon{}
	for _, a := range s.profiles {
		if a != nil {
			byID[a.profileID()] = a
		}
	}
	for id, profile := range settings.Profiles {
		if byID[id] == nil || (profile.PremeasureAt != "" && !clockPattern.MatchString(profile.PremeasureAt)) {
			return ErrLiveSettingsInvalid
		}
	}
	if s.tracker != nil {
		s.tracker.shieldDisabled.Store(!settings.PlaybackShield)
		if !settings.PlaybackShield {
			s.tracker.releaseShieldWaiters()
		}
	}
	for id, profile := range settings.Profiles {
		a := byID[id]
		if a.live == nil {
			continue
		}
		measure, at := profile.MeasureOnOpen, profile.PremeasureAt
		before := a.premeasureAt()
		a.live.measureOnOpen.Store(&measure)
		a.live.mu.Lock()
		a.live.premeasureAt = &at
		a.live.mu.Unlock()
		changed := before != at
		if changed {
			select {
			case a.live.wake <- struct{}{}:
			default:
			}
		}
	}
	return nil
}

// releaseShieldWaiters lets background work that waits for viewers to stop
// go on at once, after the owner turned the Playback Shield off.
func (tracker *playbackTracker) releaseShieldWaiters() {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if tracker.idleWait != nil {
		close(tracker.idleWait)
		tracker.idleWait = nil
	}
}
