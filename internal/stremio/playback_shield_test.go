package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// TestPlaybackShieldPausesBackgroundWorkUntilLiveEnds proves waitForPlaybackShield
// yields while a live stream is playing and resumes immediately when the stream
// finishes.
func TestPlaybackShieldPausesBackgroundWorkUntilLiveEnds(t *testing.T) {
	prevPoll := playbackShieldPoll
	playbackShieldPoll = 500 * time.Millisecond
	defer func() { playbackShieldPoll = prevPoll }()

	tracker := newPlaybackTracker("")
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
		resumed <- a.waitForPlaybackShield(context.Background(), time.Now().Add(5*time.Second), 1)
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

	key := "kids|Liv|play/file-emhe"
	ctx, cancel := context.WithCancel(context.Background())

	req := httptest.NewRequest(http.MethodGet, "/play/file-emhe/episode.mkv", nil)
	req.RemoteAddr = "198.51.100.50:55555"
	report, status := tracker.admit(key, requestViewer{Name: "Liv", Profile: "kids", MaxConcurrentStreams: 1}, playbackInfo{Kind: "series", Title: "Show", IMDb: "tt111"}, req, 0, cancel)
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
	resp, _ := get(t, srv.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=0-2")
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("immediate reconnect after terminate = %d, want 410", resp.StatusCode)
	}

	// After cooldown expires, playback works again normally.
	now = now.Add(terminatedCooldown + time.Second)
	resp, _ = get(t, srv.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=0-2")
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
