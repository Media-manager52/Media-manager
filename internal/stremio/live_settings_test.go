package stremio

import (
	"testing"
	"time"
)

func TestLiveSettingsApplyAtOnceAndFallBackToEnv(t *testing.T) {
	main := &addon{cfg: config{MeasureOnOpen: false, PremeasureAt: "03:45"}, live: newLiveProfile()}
	kids := &addon{cfg: config{KidsMode: true, MeasureOnOpen: true, PremeasureAt: "05:30"}, live: newLiveProfile()}
	tracker := newPlaybackTracker("")
	server := &Server{profiles: []*addon{main, kids}, tracker: tracker}

	got := server.LiveSettings()
	if !got.PlaybackShield || got.Profiles["main"].PremeasureAt != "03:45" || !got.Profiles["kids"].MeasureOnOpen {
		t.Fatalf("defaults from .env = %+v", got)
	}
	if err := server.ApplyLiveSettings(LiveSettings{Profiles: map[string]ProfileLiveSettings{"main": {PremeasureAt: "25:00"}}}); err != ErrLiveSettingsInvalid {
		t.Fatalf("bad time err = %v", err)
	}
	if err := server.ApplyLiveSettings(LiveSettings{Profiles: map[string]ProfileLiveSettings{"adult": {}}}); err != ErrLiveSettingsInvalid {
		t.Fatalf("unknown profile err = %v", err)
	}

	// Background work waiting for viewers is released when the shield goes off.
	tracker.mu.Lock()
	wait := make(chan struct{})
	tracker.idleWait = wait
	tracker.mu.Unlock()
	if err := server.ApplyLiveSettings(LiveSettings{PlaybackShield: false, Profiles: map[string]ProfileLiveSettings{"main": {MeasureOnOpen: true, PremeasureAt: ""}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wait:
	case <-time.After(time.Second):
		t.Fatal("waiters not released")
	}
	if !main.measureOnOpen() || main.premeasureAt() != "" || !tracker.shieldDisabled.Load() {
		t.Fatal("main settings not applied")
	}
	if !kids.measureOnOpen() || kids.premeasureAt() != "05:30" {
		t.Fatal("kids changed although not given")
	}
	select {
	case <-main.live.wake:
	default:
		t.Fatal("night scheduler not nudged after a new time")
	}
}
