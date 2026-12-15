package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestConcurrentLimitDecisionTable protects the per-viewer stream limit:
// starts below the limit are admitted, a start over the limit is refused, and
// the refusal carries the Danish message naming the number of screens.
func TestConcurrentLimitDecisionTable(t *testing.T) {
	type testCase struct {
		name        string
		limit       int
		active      int
		wantBlocked bool
		wantMessage string
	}
	cases := []testCase{
		{name: "limit 0 is unlimited", limit: 0, active: 3, wantBlocked: false},
		{name: "limit 1 refuses second screen", limit: 1, active: 1, wantBlocked: true, wantMessage: "Der ses allerede på 1 skærm"},
		{name: "limit 2 refuses third screen", limit: 2, active: 2, wantBlocked: true, wantMessage: "Der ses allerede på 2 skærme"},
		{name: "limit 5 refuses sixth screen", limit: 5, active: 5, wantBlocked: true, wantMessage: "Der ses allerede på 5 skærme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
			tracker := newPlaybackTracker("")
			tracker.now = func() time.Time { return now }
			viewer := requestViewer{Name: "Mor", Profile: "main", MaxConcurrentStreams: tc.limit}

			for i := 0; i < tc.active; i++ {
				slug := fmt.Sprintf("film-%d", i)
				req := httptest.NewRequest(http.MethodGet, "/play/"+slug+"/x.mkv", nil)
				req.RemoteAddr = fmt.Sprintf("198.51.100.%d:5000", i+10)
				info := playbackInfo{Kind: "movie", Title: fmt.Sprintf("Film %d", i), IMDb: fmt.Sprintf("tt%07d", i+1)}
				report, status := tracker.admit(playbackKey(viewer, "play/"+slug), viewer, info, req, 0, nil)
				if status != 0 {
					t.Fatalf("invariant: starts under the configured limit must be admitted; start %d got status %d", i+1, status)
				}
				report(5<<20, false)
			}

			nextReq := httptest.NewRequest(http.MethodGet, "/play/next/x.mkv", nil)
			nextReq.RemoteAddr = "198.51.100.99:60000"
			nextInfo := playbackInfo{Kind: "movie", Title: "Næste", IMDb: "tt9999999"}

			message, blocked := tracker.limitMessageFor(viewer, nextInfo, clientAddress(nextReq))
			if blocked != tc.wantBlocked {
				t.Fatalf("invariant: a start over max_concurrent_streams must be refused and under it admitted; blocked=%v want %v", blocked, tc.wantBlocked)
			}
			if tc.wantBlocked && message != tc.wantMessage {
				t.Fatalf("invariant: refusal must name the limit in Danish; message=%q want %q", message, tc.wantMessage)
			}

			_, status := tracker.admit(playbackKey(viewer, "play/next"), viewer, nextInfo, nextReq, 0, nil)
			if tc.wantBlocked && status != http.StatusTooManyRequests {
				t.Fatalf("invariant: over-limit admission must return 429; got %d", status)
			}
			if !tc.wantBlocked && status != 0 {
				t.Fatalf("invariant: an admitted or unlimited start must return 0; got %d", status)
			}
		})
	}
}

// TestConcurrentLimitTwoThirdStartUsesDanishMessageVideo protects the owner
// path for limit 2: a third start is not the film, it is the Danish message
// video identified by the /besked stream URL.
func TestConcurrentLimitTwoThirdStartUsesDanishMessageVideo(t *testing.T) {
	mm, root := fixture(t)
	_, addon := newTestAddon(t, mm, root)
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := store.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	two := 2
	if _, err := store.update("Liv", nil, nil, nil, &two, nil, nil); err != nil {
		t.Fatal(err)
	}

	tracker := newPlaybackTracker("")
	var generated []string
	tracker.messageVideoFn = func(_ context.Context, message string) ([]byte, error) {
		generated = append(generated, message)
		return []byte("FAKE-MESSAGE-VIDEO"), nil
	}
	handler, err := newProfileHandler(store, tracker, addon)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	viewer := requestViewer{Name: "Liv", Profile: "main"}
	start := func(name, imdb string) func(int64, bool) {
		slug := strings.ReplaceAll(name, " ", "")
		r := httptest.NewRequest(http.MethodGet, "/play/"+slug+"/x.mkv", nil)
		r.RemoteAddr = "198.51.100.10:1234"
		key := playbackRequestKey(viewer, "play/"+slug, r)
		report, status := tracker.admit(key, viewer, playbackInfo{Kind: "movie", Title: name, IMDb: imdb}, r, 0, nil)
		if status != 0 {
			t.Fatalf("invariant: the first two streams under limit 2 must be admitted; %s got %d", name, status)
		}
		report(5<<20, false)
		return report
	}
	reportA := start("Film A", "tt1111111")
	reportB := start("Film B", "tt2222222")
	defer func() {
		reportA(5<<20, true)
		reportB(5<<20, true)
	}()

	response, body := get(t, server.URL+"/"+liv.Token+"/play/file-matrix/The.Matrix.1999.mkv")
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "video/mp4" || body != "FAKE-MESSAGE-VIDEO" {
		t.Fatalf("invariant: the third start over limit 2 must be replaced by the Danish message video; status=%d body=%q", response.StatusCode, body)
	}
	if len(generated) != 1 || generated[0] != "Der ses allerede på 2 skærme" {
		t.Fatalf("invariant: the over-limit video must carry the Danish limit message; generated=%v", generated)
	}

	response, body = get(t, server.URL+"/"+liv.Token+"/stream/movie/tt0133093.json")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("invariant: the over-limit stream list must be served; status=%d", response.StatusCode)
	}
	var list struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Streams) != 1 {
		t.Fatalf("invariant: an over-limit stream list must offer exactly the message video; streams=%s", body)
	}
	title, _ := list.Streams[0]["title"].(string)
	url, _ := list.Streams[0]["url"].(string)
	if title != "Der ses allerede på 2 skærme" || !strings.Contains(url, liv.Token+"/besked") {
		t.Fatalf("invariant: over-limit stream must name the Danish message and the besked video id; stream=%v", list.Streams[0])
	}
}

// TestStaleSessionExpiryFreesSlot protects the safety net: a session that is
// no longer active must eventually leave the live map and stop holding the
// viewer's only slot.
func TestStaleSessionExpiryFreesSlot(t *testing.T) {
	now := time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{Name: "Mor", Profile: "main", MaxConcurrentStreams: 1}

	reqA := httptest.NewRequest(http.MethodGet, "/play/a/x.mkv", nil)
	reqA.RemoteAddr = "198.51.100.10:50001"
	keyA := playbackKey(viewer, "play/a")
	infoA := playbackInfo{Kind: "movie", Title: "Film A", IMDb: "tt1111111"}
	reportA, status := tracker.admit(keyA, viewer, infoA, reqA, 0, nil)
	if status != 0 {
		t.Fatalf("invariant: the first stream must be admitted; got %d", status)
	}
	reportA(5<<20, true)

	reqB := httptest.NewRequest(http.MethodGet, "/play/b/x.mkv", nil)
	reqB.RemoteAddr = "198.51.100.11:50002"
	infoB := playbackInfo{Kind: "movie", Title: "Film B", IMDb: "tt2222222"}
	if _, status := tracker.admit(playbackKey(viewer, "play/b"), viewer, infoB, reqB, 0, nil); status != http.StatusTooManyRequests {
		t.Fatalf("invariant: a freshly finished stream still holds the only slot during grace; got %d", status)
	}

	now = now.Add(30 * 24 * time.Hour)
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	tracker.mu.Unlock()
	tracker.writeHistory(write)

	tracker.mu.Lock()
	_, stillTracked := tracker.sessions[keyA]
	tracker.mu.Unlock()
	if stillTracked {
		t.Fatal("invariant: a stale session must expire and leave the live map after the timeout")
	}

	reportB, status := tracker.admit(playbackKey(viewer, "play/b"), viewer, infoB, reqB, 0, nil)
	if status != 0 {
		t.Fatalf("invariant: expiring a stale session must free the viewer's slot; got %d", status)
	}
	reportB(512, true)
}

// TestStopOrFinishedPlaybackFreesSlot protects the slot release paths: both
// terminating an active session and finishing playback must let the next
// distinct title start once the session no longer holds the slot.
func TestStopOrFinishedPlaybackFreesSlot(t *testing.T) {
	type testCase struct {
		name    string
		release func(t *testing.T, tracker *playbackTracker, key string, report func(int64, bool), now *time.Time)
	}
	cases := []testCase{
		{
			name: "terminating the active session frees the slot",
			release: func(t *testing.T, tracker *playbackTracker, key string, _ func(int64, bool), _ *time.Time) {
				found, _ := tracker.terminate(key)
				if !found {
					t.Fatal("invariant: terminating an active session must find and remove it")
				}
			},
		},
		{
			name: "a finished playback frees the slot after the grace window",
			release: func(t *testing.T, _ *playbackTracker, _ string, report func(int64, bool), now *time.Time) {
				report(5<<20, true)
				*now = (*now).Add(playbackPlayingGrace + time.Second)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
			tracker := newPlaybackTracker("")
			tracker.now = func() time.Time { return now }
			viewer := requestViewer{Name: "Mor", Profile: "main", MaxConcurrentStreams: 1}

			reqA := httptest.NewRequest(http.MethodGet, "/play/a/x.mkv", nil)
			reqA.RemoteAddr = "198.51.100.20:50001"
			keyA := playbackKey(viewer, "play/a")
			reportA, status := tracker.admit(keyA, viewer, playbackInfo{Kind: "movie", Title: "Film A", IMDb: "tt1111111"}, reqA, 0, nil)
			if status != 0 {
				t.Fatalf("invariant: the first stream must be admitted; got %d", status)
			}
			reportA(2<<20, false)

			reqB := httptest.NewRequest(http.MethodGet, "/play/b/x.mkv", nil)
			reqB.RemoteAddr = "198.51.100.21:50002"
			infoB := playbackInfo{Kind: "movie", Title: "Film B", IMDb: "tt2222222"}
			if _, status := tracker.admit(playbackKey(viewer, "play/b"), viewer, infoB, reqB, 0, nil); status != http.StatusTooManyRequests {
				t.Fatalf("invariant: while the first slot is active a second title must be refused; got %d", status)
			}

			tc.release(t, tracker, keyA, reportA, &now)

			reportB, status := tracker.admit(playbackKey(viewer, "play/b"), viewer, infoB, reqB, 0, nil)
			if status != 0 {
				t.Fatalf("invariant: releasing the slot must admit the next stream; got %d", status)
			}
			reportB(512, true)
		})
	}
}

// TestPlaybackShieldCountsViewersAcrossStartAndStop protects the shield's
// LiveStreams count: each active viewer contributes once and a stopped stream
// removes exactly that viewer.
func TestPlaybackShieldCountsViewersAcrossStartAndStop(t *testing.T) {
	now := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	mor := requestViewer{Name: "Mor", Profile: "main"}
	far := requestViewer{Name: "Far", Profile: "main"}
	reqMor := httptest.NewRequest(http.MethodGet, "/play/a/x.mkv", nil)
	reqMor.RemoteAddr = "198.51.100.30:50001"
	reqFar := httptest.NewRequest(http.MethodGet, "/play/b/x.mkv", nil)
	reqFar.RemoteAddr = "198.51.100.31:50002"

	reportMor := tracker.begin(playbackKey(mor, "play/a"), mor, playbackInfo{Kind: "movie", Title: "Film A", IMDb: "tt1111111"}, reqMor, 0)
	if got := tracker.shieldStatus(); !got.Enabled || !got.Active || got.LiveStreams != 1 {
		t.Fatalf("invariant: the shield must count the first active viewer; status=%+v", got)
	}

	reportFar := tracker.begin(playbackKey(far, "play/b"), far, playbackInfo{Kind: "movie", Title: "Film B", IMDb: "tt2222222"}, reqFar, 0)
	if got := tracker.shieldStatus(); !got.Active || got.LiveStreams != 2 {
		t.Fatalf("invariant: the shield must count both active viewers; status=%+v", got)
	}

	reportFar(512, true)
	if got := tracker.shieldStatus(); !got.Active || got.LiveStreams != 1 {
		t.Fatalf("invariant: stopping one viewer must leave exactly the other; status=%+v", got)
	}

	reportMor(512, true)
	if got := tracker.shieldStatus(); got.Active || got.LiveStreams != 0 || !got.Enabled {
		t.Fatalf("invariant: stopping the last stream must make the shield idle but enabled; status=%+v", got)
	}
}

// TestPlaybackShieldTurnsOnInsideQuietGraceAndReleasesAfterFullQuiet
// protects the grace rule: a new stream inside the 15-second quiet period turns
// the pause back on and restarts the full quiet period.
func TestPlaybackShieldTurnsOnInsideQuietGraceAndReleasesAfterFullQuiet(t *testing.T) {
	start := time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC)
	now := start
	liveAt := func(t time.Time) int {
		switch elapsed := t.Sub(start); {
		case elapsed < 5*time.Second:
			return 1
		case elapsed < 10*time.Second:
			return 0 // first stream stops at 5s
		case elapsed < 15*time.Second:
			return 1 // new stream starts at 10s, inside the 15s quiet grace
		default:
			return 0 // last stream stops at 15s
		}
	}
	sleeps := 0
	gate := &trackerShield{
		liveStreams: func() int { return liveAt(now) },
		enabled:     func() bool { return true },
		now:         func() time.Time { return now },
		sleep: func(_ context.Context, d time.Duration) bool {
			sleeps++
			now = now.Add(d)
			return true
		},
		grace: playbackShieldGrace,
		poll:  playbackShieldPoll,
	}
	if got := gate.status(); !got.Active || got.LiveStreams != 1 {
		t.Fatalf("invariant: the shield must be active while a viewer is streaming; status=%+v", got)
	}
	if !gate.wait(context.Background(), time.Time{}) {
		t.Fatal("invariant: the shield wait must resume after the final quiet period")
	}
	if want := 30 * time.Second; now.Sub(start) != want {
		t.Fatalf("invariant: a new stream inside the grace window must restart the 15s quiet period; resumed at %v, want %v", now.Sub(start), want)
	}
	if sleeps == 0 {
		t.Fatal("invariant: background work must have waited while the shield was active")
	}
	if got := gate.status(); got.Active || got.LiveStreams != 0 {
		t.Fatalf("invariant: the shield must be idle after the quiet period; status=%+v", got)
	}
}

// TestScheduledCatalogDeferralDoesNotMoveOrDuplicateRun protects the scheduled
// rebuild: while deferred it must not consume the due check, and on release it
// must run exactly once.
func TestScheduledCatalogDeferralDoesNotMoveOrDuplicateRun(t *testing.T) {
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

	script := filepath.Join(defaults, "gen_catalog_snapshot.py")
	shield.pause(1)
	dueCalls := 0
	done := make(chan bool, 1)
	go func() {
		done <- a.refreshScheduledCatalog(context.Background(), script, Secrets{}, func() bool {
			dueCalls++
			return true
		})
	}()

	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("invariant: a scheduled catalog rebuild must wait for the Playback Shield")
	}
	if dueCalls != 0 {
		t.Fatalf("invariant: a deferred run must not consume or move its due check while the shield is active; dueCalls=%d", dueCalls)
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err == nil {
		t.Fatal("invariant: a deferred run must not install a snapshot while the shield is active")
	}

	shield.resume()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("invariant: the deferred run must execute once when the shield releases")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("invariant: the deferred run must resume after the shield releases")
	}
	if dueCalls != 1 {
		t.Fatalf("invariant: deferral must not duplicate the scheduled run; dueCalls=%d want 1", dueCalls)
	}
	if _, err := os.Stat(cfg.CatalogSnapshot); err != nil {
		t.Fatalf("invariant: the deferred run must install its snapshot: %v", err)
	}

	if ok := a.refreshScheduledCatalog(context.Background(), script, Secrets{}, func() bool {
		dueCalls++
		return false
	}); ok {
		t.Fatal("invariant: after the deferred run, a not-due schedule must not run again")
	}
	if dueCalls != 2 {
		t.Fatalf("invariant: each schedule check must evaluate due exactly once; dueCalls=%d want 2", dueCalls)
	}
}
