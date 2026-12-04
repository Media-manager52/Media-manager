package stremio

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A player's range requests for one stream become one session under the
// viewer's name, with position and state; an idle session moves to the
// saved history, and a quick look at a file is no session at all.
func TestPlaybackDashboardFollowsAViewersStream(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	dir := t.TempDir()
	store := newViewerStore(filepath.Join(dir, "viewers.json"))
	liv, _ := store.add("Liv", "kids")
	tracker := newPlaybackTracker(filepath.Join(dir, "playback-history.json"))
	clock := time.Now()
	tracker.now = func() time.Time { return clock }
	handler, err := newProfileHandler(store, tracker, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	for _, byteRange := range []string{"bytes=0-", "bytes=2-"} {
		request, _ := http.NewRequest(http.MethodGet, server.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", nil)
		request.Header.Set("Range", byteRange)
		request.Header.Set("User-Agent", "ExoPlayerLib/2.19.1")
		response, err := http.DefaultClient.Do(request)
		if err != nil || response.StatusCode != http.StatusPartialContent {
			t.Fatalf("play: %v %v", response, err)
		}
		response.Body.Close()
	}
	// The test file is tiny; pretend a real stream was read.
	tracker.mu.Lock()
	for _, session := range tracker.sessions {
		session.BytesSent += playbackMinimumBytes
	}
	tracker.mu.Unlock()
	live, history := tracker.snapshot()
	if len(live) != 1 || len(history) != 0 {
		t.Fatalf("live = %+v, history = %+v", live, history)
	}
	session := live[0]
	if session.Viewer != "Liv" || session.Profile != "kids" || session.Source != "Bibliotek" || session.State != "playing" || session.Device != "Android-afspiller (Nuvio/Stremio)" || session.PositionBytes == 0 || session.Address == "" {
		t.Fatalf("session = %+v", session)
	}
	if !strings.Contains(session.ID, "play/file-emhe") {
		t.Fatalf("session id = %q", session.ID)
	}
	clock = clock.Add(2 * time.Minute)
	if live, _ := tracker.snapshot(); len(live) != 1 || live[0].State != "paused" {
		t.Fatalf("after two quiet minutes: %+v", live)
	}
	clock = clock.Add(playbackEndAfter)
	live, history = tracker.snapshot()
	if len(live) != 0 || len(history) != 1 || history[0].EndedAt == nil || history[0].Viewer != "Liv" {
		t.Fatalf("after ending: live = %+v, history = %+v", live, history)
	}
	reloaded := newPlaybackTracker(filepath.Join(dir, "playback-history.json"))
	if _, saved := reloaded.snapshot(); len(saved) != 1 || saved[0].Title != history[0].Title {
		t.Fatalf("saved history = %+v", saved)
	}
}

func TestQualityAndDeviceNames(t *testing.T) {
	for name, want := range map[string]string{"Movie.2025.2160p.WEB-DL.DV.HEVC": "4K DV", "Show.S01E02.1080p.WEB.H264": "1080p", "Film.720p.HDR10.x265": "720p HDR", "plain.mkv": ""} {
		if got := qualityLabel(name, ""); got != want {
			t.Errorf("qualityLabel(%q) = %q, want %q", name, got, want)
		}
	}
	if got := qualityLabel("x.mkv", "1920x720"); got != "1080p" {
		t.Errorf("wide 1080p film = %q", got)
	}
	if got := qualityLabel("x.mkv", "3840x1600"); got != "4K" {
		t.Errorf("wide 4K film = %q", got)
	}
	if got := qualityLabel("x.mkv", "1920x1080"); got != "1080p" {
		t.Errorf("1080 fact = %q", got)
	}
	if got := qualityLabel("x.mkv", "3840x2160"); got != "4K" {
		t.Errorf("resolution fact = %q", got)
	}
	if deviceName("Stremio/4.4 (Windows)") != "Stremio" || deviceName("") != "" {
		t.Error("device names")
	}
}
