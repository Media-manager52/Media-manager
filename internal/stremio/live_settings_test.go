package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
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

// TestTurningPlaybackShieldOffDoesNotEndActivePlayback proves that saving the
// shield off lets background work continue at once but neither cancels the
// running stream nor removes the active playback session.
func TestTurningPlaybackShieldOffDoesNotEndActivePlayback(t *testing.T) {
	tracker := newPlaybackTracker("")
	var cancelled atomic.Bool
	req := httptest.NewRequest(http.MethodGet, "/play/1/movie.mkv", nil)
	req.RemoteAddr = "198.51.100.1:40000"
	const key = "main|Mor|play/1"
	report, status := tracker.admit(key, requestViewer{Name: "Mor", Profile: "main"},
		playbackInfo{Kind: "movie", Title: "Druk", IMDb: "tt10288566"}, req, 0,
		func() { cancelled.Store(true) })
	if status != 0 {
		t.Fatalf("admit status = %d", status)
	}
	report(5<<20, false)
	if live, _ := tracker.snapshot(); len(live) != 1 || live[0].State != "playing" {
		t.Fatalf("live playback before shield off = %+v", live)
	}

	main := &addon{cfg: config{PremeasureAt: "03:45"}, live: newLiveProfile()}
	kids := &addon{cfg: config{KidsMode: true, PremeasureAt: "05:30"}, live: newLiveProfile()}
	server := &Server{profiles: []*addon{main, kids}, tracker: tracker}
	if err := server.ApplyLiveSettings(LiveSettings{PlaybackShield: false, Profiles: map[string]ProfileLiveSettings{
		"main": {MeasureOnOpen: true, PremeasureAt: "11:00"},
		"kids": {MeasureOnOpen: false, PremeasureAt: "05:30"},
	}}); err != nil {
		t.Fatal(err)
	}
	if server.LiveSettings().PlaybackShield {
		t.Fatal("live settings still report the shield on")
	}
	if cancelled.Load() {
		t.Fatal("turning the shield off cancelled the running stream")
	}
	statusView := server.PlaybackShield()
	if statusView.Enabled || statusView.Active || statusView.LiveStreams != 1 {
		t.Fatalf("shield status after off = %+v, want disabled with one live stream", statusView)
	}
	if session, ok := tracker.session(key); !ok || session.BytesSent != 5<<20 || session.FailureCode != "" {
		t.Fatalf("active playback session after off = %+v, found=%v", session, ok)
	}
	// The same running stream can keep sending bytes after the change.
	report(10<<20, false)
	if session, ok := tracker.session(key); !ok || session.BytesSent != 10<<20 {
		t.Fatalf("stream did not continue after shield off: %+v found=%v", session, ok)
	}
	if live, _ := tracker.snapshot(); len(live) != 1 || live[0].State != "playing" {
		t.Fatalf("live playback after shield off = %+v", live)
	}
	// Background work no longer waits while the stream is active.
	if !tracker.shield.wait(context.Background(), time.Time{}) {
		t.Fatal("background work stayed paused with the shield off")
	}
	report(10<<20, true)
}
