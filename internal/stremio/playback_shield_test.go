package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestPlaybackShieldPausesBackgroundWorkUntilLiveEnds proves waitForPlaybackShield
// yields while a live stream is playing and resumes immediately when the stream
// finishes.
func TestPlaybackShieldPausesBackgroundWorkUntilLiveEnds(t *testing.T) {
	tracker := newPlaybackTracker("")
	if shield, ok := tracker.shield.(*trackerShield); ok {
		shield.grace, shield.poll = 10*time.Millisecond, 10*time.Millisecond
	}
	a := &addon{playback: tracker}

	if status := tracker.shieldStatus(); !status.Enabled || status.Active || status.LiveStreams != 0 {
		t.Fatalf("idle shield = %+v", status)
	}

	req := httptest.NewRequest(http.MethodGet, "/play/1/movie.mkv", nil)
	req.RemoteAddr = "198.51.100.1:40000"
	report := tracker.begin("main|Mor|play/1", requestViewer{Name: "Mor", Profile: "main"}, playbackInfo{Kind: "movie", Title: "Druk", IMDb: "tt10288566"}, req, 0)

	if status := tracker.shieldStatus(); !status.Active || status.LiveStreams != 1 {
		t.Fatalf("active shield = %+v", status)
	}

	resumed := make(chan bool, 1)
	go func() {
		resumed <- a.waitForPlaybackShield(context.Background(), time.Now().Add(5*time.Second))
	}()

	select {
	case <-resumed:
		t.Fatal("Playback Shield resumed while a live stream was still open")
	case <-time.After(40 * time.Millisecond):
	}

	// Closing the open transfer wakes the waiting background goroutine immediately.
	report(512, true)
	select {
	case ok := <-resumed:
		if !ok {
			t.Fatal("waitForPlaybackShield returned false after stream ended")
		}
	case <-time.After(time.Second):
		t.Fatal("waitForPlaybackShield did not wake after live stream ended")
	}
}

// fakePlaybackShield is a controllable playbackShieldGate for unit tests.
type fakePlaybackShield struct {
	mu      sync.Mutex
	held    chan struct{}
	entered chan struct{}
	state   PlaybackShieldStatus
	waits   int
}

func newFakePlaybackShield() *fakePlaybackShield {
	return &fakePlaybackShield{
		entered: make(chan struct{}, 16),
		state:   PlaybackShieldStatus{Enabled: true},
	}
}

func (f *fakePlaybackShield) pause(live int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = PlaybackShieldStatus{Enabled: true, Active: true, LiveStreams: live}
	if f.held == nil {
		f.held = make(chan struct{})
	}
}

func (f *fakePlaybackShield) set(status PlaybackShieldStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = status
}

func (f *fakePlaybackShield) resume() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = PlaybackShieldStatus{Enabled: true}
	if f.held != nil {
		close(f.held)
		f.held = nil
	}
}

func (f *fakePlaybackShield) wait(ctx context.Context, until time.Time) bool {
	f.mu.Lock()
	held := f.held
	f.waits++
	f.mu.Unlock()
	if held != nil {
		select {
		case f.entered <- struct{}{}:
		default:
		}
		select {
		case <-held:
		case <-ctx.Done():
			return false
		}
	}
	return ctx.Err() == nil && (until.IsZero() || !time.Now().After(until))
}

func (f *fakePlaybackShield) status() PlaybackShieldStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

// TestPlaybackShieldGateWaitsForGraceAfterTheLastStream proves the gating
// rules with a fake clock and fake stream count: background work stays paused
// while anyone watches, waits a short grace period after the last stream, and
// starts the grace over when a new stream begins.
func TestPlaybackShieldGateWaitsForGraceAfterTheLastStream(t *testing.T) {
	start := time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	now := start
	live := 2
	sleeps := 0
	gate := &trackerShield{
		liveStreams: func() int { return live },
		enabled:     func() bool { return true },
		now:         func() time.Time { return now },
		sleep: func(_ context.Context, d time.Duration) bool {
			sleeps++
			now = now.Add(d)
			switch elapsed := now.Sub(start); {
			case elapsed >= 10*time.Second && elapsed < 17*time.Second:
				live = 0
			case elapsed >= 17*time.Second && elapsed < 40*time.Second:
				live = 1
			case elapsed >= 40*time.Second:
				live = 0
			}
			return true
		},
		grace: 15 * time.Second,
		poll:  5 * time.Second,
	}
	if !gate.wait(context.Background(), time.Time{}) {
		t.Fatal("gate did not resume")
	}
	if got, want := now.Sub(start), 55*time.Second; got != want {
		t.Fatalf("resumed at %v, want %v (stream stopped at 40s + 15s grace)", got, want)
	}
	if sleeps == 0 {
		t.Fatal("gate never waited")
	}
}

// TestPlaybackShieldGateHonorsOffDeadlineAndCancellation covers the bypasses:
// a disabled shield never waits, a deadline ends the wait without starting
// work late, and cancelling the context stops the wait.
func TestPlaybackShieldGateHonorsOffDeadlineAndCancellation(t *testing.T) {
	start := time.Now()
	off := &trackerShield{
		liveStreams: func() int { return 3 },
		enabled:     func() bool { return false },
		now:         func() time.Time { return start },
		sleep: func(context.Context, time.Duration) bool {
			t.Fatal("slept while the shield was off")
			return false
		},
		grace: 15 * time.Second,
		poll:  5 * time.Second,
	}
	if !off.wait(context.Background(), time.Time{}) {
		t.Fatal("disabled shield blocked background work")
	}

	now := start
	deadline := start.Add(12 * time.Second)
	held := &trackerShield{
		liveStreams: func() int { return 1 },
		enabled:     func() bool { return true },
		now:         func() time.Time { return now },
		sleep: func(_ context.Context, d time.Duration) bool {
			now = now.Add(d)
			return true
		},
		grace: 15 * time.Second,
		poll:  5 * time.Second,
	}
	if held.wait(context.Background(), deadline) {
		t.Fatal("background work started after its deadline")
	}
	if now.After(deadline) {
		t.Fatalf("waited until %v, past deadline %v", now, deadline)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if (&trackerShield{
		liveStreams: func() int { return 1 },
		enabled:     func() bool { return true },
		now:         func() time.Time { return start },
		sleep:       func(context.Context, time.Duration) bool { return true },
	}).wait(ctx, time.Time{}) {
		t.Fatal("cancelled wait succeeded")
	}
}

// TestTurningTheShieldOffReleasesWaitingBackgroundWork proves that the live
// setting takes effect immediately even while a stream is still open.
func TestTurningTheShieldOffReleasesWaitingBackgroundWork(t *testing.T) {
	tracker := newPlaybackTracker("")
	req := httptest.NewRequest(http.MethodGet, "/play/1/movie.mkv", nil)
	req.RemoteAddr = "198.51.100.1:40000"
	report := tracker.begin("main|Mor|play/1", requestViewer{Name: "Mor", Profile: "main"}, playbackInfo{Kind: "movie", Title: "Druk", IMDb: "tt10288566"}, req, 0)
	report(2<<20, false)
	defer report(2<<20, true)

	a := &addon{playback: tracker}
	resumed := make(chan bool, 1)
	go func() {
		resumed <- a.waitForPlaybackShield(context.Background(), time.Time{})
	}()
	deadline := time.Now().Add(time.Second)
	for {
		tracker.mu.Lock()
		waiting := tracker.idleWait != nil
		tracker.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background work did not start waiting")
		}
		time.Sleep(time.Millisecond)
	}
	if err := (&Server{tracker: tracker}).ApplyLiveSettings(LiveSettings{PlaybackShield: false}); err != nil {
		t.Fatal(err)
	}
	select {
	case ok := <-resumed:
		if !ok {
			t.Fatal("disabling the shield returned false")
		}
	case <-time.After(time.Second):
		t.Fatal("disabling the shield did not release background work")
	}
}

// TestPlaybackShieldPausesPremeasureUntilStreamsStop proves nightly premeasure
// waits for the Playback Shield and resumes automatically when the fake shield
// releases it.
func TestPlaybackShieldPausesPremeasureUntilStreamsStop(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	films := a.premeasureFilms()
	if len(films) != 1 {
		t.Fatalf("films = %+v", films)
	}
	shield.pause(2)
	done := make(chan struct{})
	go func() {
		a.premeasureRun(context.Background(), films, []int{0}, time.Time{}, func(int, premeasureResult) {})
		close(done)
	}()
	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("premeasure did not wait for the Playback Shield")
	}
	if len(m.prepares) != 0 {
		t.Fatalf("prepared while streams were active: %v", m.prepares)
	}
	shield.resume()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("premeasure did not resume after streams stopped")
	}
	if len(m.prepares) != 1 || m.prepares[0] != idDanish {
		t.Fatalf("prepares = %v, want [%s]", m.prepares, idDanish)
	}
}

// TestPlaybackShieldPausesExploreMeasuringUntilStreamsStop proves the
// speculative explore measurement waits before spending its nightly budget and
// resumes when the streams stop.
func TestPlaybackShieldPausesExploreMeasuringUntilStreamsStop(t *testing.T) {
	releases := []usenetRelease{
		{ID: idUHD, Title: "Film.2019.2160p.BluRay.REMUX-U", Indexer: "One"},
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	m := &premeasureMM{releases: releases, audio: map[string][]string{idBluRay: {"da", "en"}, idWeb: {"en"}, idUHD: {"en"}}}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(1)
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	shield.pause(1)
	done := make(chan premeasureResult, 1)
	go func() {
		done <- a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	}()
	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("explore measuring did not wait for the Playback Shield")
	}
	if len(m.prepares) != 0 || a.usenet.exploreLeft.Load() != 1 {
		t.Fatalf("explored while a stream was active: prepares=%v budget=%d", m.prepares, a.usenet.exploreLeft.Load())
	}
	shield.resume()
	select {
	case result := <-done:
		if result.Outcome != premeasureCovered || len(result.Attempts) != 1 || !result.Attempts[0].Explored {
			t.Fatalf("result = %+v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("explore measuring did not resume after streams stopped")
	}
	if a.usenet.exploreLeft.Load() != 0 || len(m.prepares) != 1 {
		t.Fatalf("after resume: budget=%d prepares=%v", a.usenet.exploreLeft.Load(), m.prepares)
	}
}

// TestPlaybackShieldPausesScheduledCatalogRebuildUntilStreamsStop proves a
// scheduled catalog rebuild waits for the Playback Shield and runs as soon as
// the fake shield releases it.
func TestPlaybackShieldPausesScheduledCatalogRebuildUntilStreamsStop(t *testing.T) {
	defaults, next := fakeGenerator(t)
	t.Setenv("STREMIO_CATALOG_DEFAULTS_DIR", defaults)
	data := t.TempDir()
	t.Setenv("STREMIO_DATA_DIR", data)
	cfg := config{
		CatalogConfig:   filepath.Join(data, "config", "catalogs.json"),
		CatalogSnapshot: filepath.Join(data, "catalog", "catalog-snapshot.json"),
		TMDBToken:       "own-token",
	}
	a := &addon{cfg: cfg}
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	if err := os.WriteFile(next, []byte(snapshotJSON(map[string]int{"a": 30, "b": 30})), 0o644); err != nil {
		t.Fatal(err)
	}
	dueCalls := 0
	shield.pause(1)
	done := make(chan bool, 1)
	go func() {
		done <- a.refreshScheduledCatalog(context.Background(), filepath.Join(defaults, "gen_catalog_snapshot.py"), Secrets{}, func() bool {
			dueCalls++
			return true
		})
	}()
	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("scheduled catalog rebuild did not wait for the Playback Shield")
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err == nil {
		t.Fatal("catalog rebuilt while a stream was active")
	}
	if dueCalls != 0 {
		t.Fatalf("due checked %d times while paused, want 0", dueCalls)
	}
	shield.resume()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("catalog rebuild did not run after streams stopped")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("catalog rebuild did not resume after streams stopped")
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err != nil {
		t.Fatalf("catalog snapshot not installed: %v", err)
	}
	if dueCalls != 1 {
		t.Fatalf("due checked %d times, want 1", dueCalls)
	}
}

func TestReadinessIncludesThePlaybackShieldState(t *testing.T) {
	shield := newFakePlaybackShield()
	shield.set(PlaybackShieldStatus{Enabled: true, Active: true, LiveStreams: 2})
	server := &Server{profiles: []*addon{{cfg: config{}}}, tracker: &playbackTracker{shield: shield, now: time.Now}}
	got := server.Readiness()
	if len(got) != 1 || got[0].Shield == nil {
		t.Fatalf("readiness = %+v", got)
	}
	if *got[0].Shield != (PlaybackShieldStatus{Enabled: true, Active: true, LiveStreams: 2}) {
		t.Fatalf("shield = %+v", *got[0].Shield)
	}
}

// TestConcurrentStreamLimitEnforcesDistinctTitlesAllowsSeeksAndNextEpisode
// proves a viewer's max_concurrent_streams limit allows range seeks on the
// current movie and next-episode switches on the same show while rejecting a
// second simultaneous movie with HTTP 429.
func TestConcurrentStreamLimitEnforcesDistinctTitlesAllowsSeeksAndNextEpisode(t *testing.T) {
	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "Mor", Profile: "main", MaxConcurrentStreams: 1}
	req1 := httptest.NewRequest(http.MethodGet, "/play/file-a/a.mkv", nil)
	req1.RemoteAddr = "198.51.100.10:50001"
	movieA := playbackInfo{Kind: "movie", Title: "Movie A", IMDb: "tt0000001"}
	movieB := playbackInfo{Kind: "movie", Title: "Movie B", IMDb: "tt0000002"}

	// First stream is allowed.
	if !tracker.checkConcurrentLimit(viewer, "main|Mor|play/file-a", movieA, req1) {
		t.Fatal("first stream should be allowed")
	}
	reportA := tracker.begin("main|Mor|play/file-a", viewer, movieA, req1, 0)
	reportA(5<<20, false) // still open

	// Range seek on the exact same stream key is ALWAYS allowed.
	if !tracker.checkConcurrentLimit(viewer, "main|Mor|play/file-a", movieA, req1) {
		t.Fatal("range seek on active stream must be allowed")
	}

	// Second distinct movie at the same time is refused.
	req2 := httptest.NewRequest(http.MethodGet, "/play/file-b/b.mkv", nil)
	req2.RemoteAddr = "198.51.100.11:50002"
	if tracker.checkConcurrentLimit(viewer, "main|Mor|play/file-b", movieB, req2) {
		t.Fatal("second concurrent movie must be refused under max_concurrent_streams=1")
	}

	// Another viewer is unaffected by Mor's limit.
	other := requestViewer{Name: "Far", Profile: "main", MaxConcurrentStreams: 1}
	if !tracker.checkConcurrentLimit(other, "main|Far|play/file-b", movieB, req2) {
		t.Fatal("another viewer must not be blocked by Mor's active stream")
	}

	// Close movie A and advance past grace -> movie B is allowed again.
	reportA(5<<20, true)
	now = now.Add(playbackPlayingGrace + time.Second)
	if !tracker.checkConcurrentLimit(viewer, "main|Mor|play/file-b", movieB, req2) {
		t.Fatal("second movie should be allowed after first paused beyond playing grace")
	}

	// Switching from closed episode 1 to episode 2 of the same show on the same
	// device is allowed immediately even within playing grace.
	ep1 := playbackInfo{Kind: "series", Title: "Show", IMDb: "tt1234567", Season: 1, Episode: 1}
	ep2 := playbackInfo{Kind: "series", Title: "Show", IMDb: "tt1234567", Season: 1, Episode: 2}
	reportEp1 := tracker.begin("main|Mor|usenet/ep1", viewer, ep1, req1, 0)
	reportEp1(4<<20, true) // burst-buffered closed transfer within grace
	if !tracker.checkConcurrentLimit(viewer, "main|Mor|usenet/ep2", ep2, req1) {
		t.Fatal("switching to next episode of same show on same device must be allowed")
	}
}

// TestTerminatePlaybackCancelsActiveStreamAndBlocksImmediateReconnect proves
// admin termination cancels in-flight contexts, records terminated_by_admin in
// history, and rejects immediate reconnects with HTTP 410 during cooldown.
func TestTerminatePlaybackCancelsActiveStreamAndBlocksImmediateReconnect(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	dir := t.TempDir()
	store := newViewerStore(filepath.Join(dir, "viewers.json"))
	liv, err := store.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	limit := 1
	if _, err := store.update("Liv", nil, nil, nil, &limit, nil, nil); err != nil {
		t.Fatal(err)
	}

	tracker := newPlaybackTracker("")
	now := time.Now().UTC()
	tracker.now = func() time.Time { return now }

	ctx, cancel := context.WithCancel(context.Background())

	req := httptest.NewRequest(http.MethodGet, "/play/file-emhe/episode.mkv", nil)
	req.RemoteAddr = "198.51.100.50:55555"
	req.Header.Set("X-Forwarded-For", "198.51.100.50")
	viewer := requestViewer{Name: "Liv", Profile: "kids", MaxConcurrentStreams: 1}
	key := playbackRequestKey(viewer, "play/file-emhe", req)
	report, status := tracker.admit(key, viewer, playbackInfo{Kind: "series", Title: "Show", IMDb: "tt111"}, req, 0, cancel)
	if status != 0 {
		t.Fatal(status)
	}
	report(2<<20, false)

	found, cancelled := tracker.terminate(key)
	if !found || cancelled != 1 {
		t.Fatalf("terminate = (%v, %d), want (true, 1)", found, cancelled)
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("active stream context was not cancelled on terminate")
	}

	live, history := tracker.snapshot()
	if len(live) != 0 || len(history) != 1 || history[0].FailureCode != "terminated_by_admin" {
		t.Fatalf("after terminate: live=%+v history=%+v", live, history)
	}

	// Reconnecting through the HTTP handler during cooldown returns 410 Gone.
	handler, err := newProfileHandler(store, tracker, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	defer srv.Close()
	resp, _ := get(t, srv.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=0-2", "X-Forwarded-For", "198.51.100.50")
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("immediate reconnect after terminate = %d, want 410", resp.StatusCode)
	}

	// After cooldown expires, playback works again normally.
	now = now.Add(terminatedCooldown + time.Second)
	resp, _ = get(t, srv.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=0-2", "X-Forwarded-For", "198.51.100.50")
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("reconnect after cooldown = %d, want 206", resp.StatusCode)
	}
}

func (tracker *playbackTracker) begin(key string, viewer requestViewer, info playbackInfo, r *http.Request, offset int64) func(int64, bool) {
	report, status := tracker.admit(key, viewer, info, r, offset, nil)
	if status != 0 {
		panic(http.StatusText(status))
	}
	return report
}
func (tracker *playbackTracker) checkConcurrentLimit(viewer requestViewer, key string, info playbackInfo, r *http.Request) bool {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return tracker.allowsLocked(tracker.now(), viewer, key, info, r)
}
