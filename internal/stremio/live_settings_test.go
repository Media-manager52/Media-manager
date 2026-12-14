package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func TestARestartDoesNotRepeatARecentPremeasureRun(t *testing.T) {
	state := t.TempDir()
	a := &addon{cfg: config{UsenetStateDir: state}}
	a.usenet = &usenetService{a: a}
	now := time.Now()
	if a.premeasuredRecently(now) {
		t.Fatal("no report but recent")
	}
	write := func(report premeasureReport) {
		raw, _ := json.Marshal(report)
		if err := os.MkdirAll(filepath.Join(state, premeasureDir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(a.usenet.premeasurePath("report.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(premeasureReport{Finished: now.Add(-2 * time.Hour)})
	if !a.premeasuredRecently(now) {
		t.Fatal("a run two hours ago is not recent")
	}
	write(premeasureReport{Finished: now.Add(-30 * time.Hour)})
	if a.premeasuredRecently(now) {
		t.Fatal("a run 30 hours ago counts as recent")
	}
	write(premeasureReport{Running: true, Started: now.Add(-time.Hour)})
	if a.premeasuredRecently(now) {
		t.Fatal("an unfinished run counts as recent")
	}
}
