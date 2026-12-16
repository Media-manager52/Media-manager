package stremio

import (
	"context"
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
	liv, _ := store.add("Liv", "kids", nil)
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
	if deviceName("Stremio/4.4 (Windows)") != "Stremio" || deviceName("okhttp/4.12.0") != "Nuvio / Android" || deviceName("Lavf/60.16.100") != "Nuvio / Afspiller" || deviceName("") != "" {
		t.Error("device names")
	}
}

func TestBufferGapBitrateSeasonPackSizeAndEpisodeSwitch(t *testing.T) {
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback.json"))
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "ViewerA", Profile: "main"}
	ep9 := playbackInfo{Kind: "series", Title: "Show", IMDb: "tt1111111", Season: 1, Episode: 9, Source: "Usenet", SizeBytes: 22_000_000_000}
	ep10 := playbackInfo{Kind: "series", Title: "Show", IMDb: "tt1111111", Season: 1, Episode: 10, Source: "Usenet", SizeBytes: 22_000_000_000}

	// Simulate an HTTP 206 range response revealing actual episode size (650 MB instead of 22 GB pack).
	req9 := httptest.NewRequest(http.MethodGet, "/usenet/ep9", nil)
	req9.RemoteAddr = "198.51.100.10:50000"
	req9.Header.Set("User-Agent", "okhttp/4.12.0")
	report9 := tracker.begin("main|ViewerA|usenet/ep9", viewer, ep9, req9, 0)
	rec := httptest.NewRecorder()
	cw := &countingWriter{
		ResponseWriter: rec,
		onTotal:        func(total int64) { tracker.noteFileSize("main|ViewerA|usenet/ep9", total) },
		report:         report9,
	}
	cw.Header().Set("Content-Range", "bytes 0-1048575/650000000")
	cw.WriteHeader(http.StatusPartialContent)
	now = now.Add(time.Second)
	report9(20<<20, true) // 20 MiB burst closed

	// 25s into the buffer gap (open == 0): must remain "playing" with smooth non-zero bitrate and real 650 MB size.
	now = now.Add(25 * time.Second)
	live, _ := tracker.snapshot()
	if len(live) != 1 || live[0].State != "playing" || live[0].BitsPerSecond <= 0 || live[0].SizeBytes != 650_000_000 {
		t.Fatalf("during buffer gap: %+v", live)
	}

	// Starting Episode 10 (>= 1 MiB) from the same viewer & address immediately retires closed Episode 9 to history.
	now = now.Add(5 * time.Second)
	req10 := httptest.NewRequest(http.MethodGet, "/usenet/ep10", nil)
	req10.RemoteAddr = "198.51.100.10:50001"
	req10.Header.Set("User-Agent", "okhttp/4.12.0")
	report10 := tracker.begin("main|ViewerA|usenet/ep10", viewer, ep10, req10, 620_000_000)
	tracker.noteFileSize("main|ViewerA|usenet/ep10", 650_000_000)
	report10(25_000_000, true) // position = 645 MB (99.2% -> near EOF)

	live, history := tracker.snapshot()
	if len(live) != 1 || live[0].Episode != 10 || len(history) != 1 || history[0].Episode != 9 {
		t.Fatalf("after episode switch: live=%+v history=%+v", live, history)
	}

	// Near-EOF closed session expires after 90s instead of waiting 4 minutes.
	now = now.Add(95 * time.Second)
	live, history = tracker.snapshot()
	if len(live) != 0 || len(history) != 2 {
		t.Fatalf("after near-EOF grace: live=%+v history=%+v", live, history)
	}

	// Shared-link history cleanup deletes only Viewer == "" rows.
	shared := requestViewer{Profile: "main"}
	rShared := tracker.begin("main||usenet/shared", shared, ep9, req9, 0)
	rShared(5<<20, true)
	now = now.Add(playbackEndAfter + time.Minute)
	_, history = tracker.snapshot()
	if len(history) != 3 {
		t.Fatalf("want 3 history rows before cleanup, got %d", len(history))
	}
	if removed, err := tracker.clearSharedHistory(context.Background()); err != nil || removed != 1 {
		t.Fatalf("clearSharedHistory = (%d, %v), want (1, nil)", removed, err)
	}
	_, history = tracker.snapshot()
	if len(history) != 2 || history[0].Viewer == "" || history[1].Viewer == "" {
		t.Fatalf("shared row remained or named rows lost: %+v", history)
	}
}

func TestSharedLinksToggleBlocksSharedTokensOnly(t *testing.T) {
	_, _, kids := newKidsAddonWithService(t)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := store.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newProfileHandler(store, newPlaybackTracker(""), owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.setSharedLinksEnabled(false); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/" + testToken + "/manifest.json", "/" + kidsTestToken + "/manifest.json"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("shared path %s answered %d when disabled, want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+liv.Token+"/manifest.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("personal viewer token answered %d, want 200", rec.Code)
	}
}

func TestTwoScreensWatchingDifferentTitlesKeepBothCards(t *testing.T) {
	now := time.Date(2026, 12, 7, 20, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker(filepath.Join(t.TempDir(), "playback.json"))
	tracker.now = func() time.Time { return now }
	viewer := requestViewer{Name: "Family", Profile: "main"}
	film := playbackInfo{Kind: "movie", Title: "Film", IMDb: "tt2000001", Source: "Usenet", SizeBytes: 4_000_000_000}
	show := playbackInfo{Kind: "series", Title: "Show", IMDb: "tt2000002", Season: 1, Episode: 1, Source: "Usenet", SizeBytes: 2_000_000_000}
	request := func(path string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "198.51.100.20:40000"
		r.Header.Set("User-Agent", "okhttp/4.12.0")
		return r
	}
	// Screen 1 buffers a burst of the film and closes its connection.
	tracker.begin("main|Family|film", viewer, film, request("/usenet/film"), 0)(30<<20, true)
	// 20 s later screen 2 starts the show on the same address.
	now = now.Add(20 * time.Second)
	showReport := tracker.begin("main|Family|show", viewer, show, request("/usenet/show"), 0)
	showReport(10<<20, false)
	if live, history := tracker.snapshot(); len(live) != 2 || len(history) != 0 {
		t.Fatalf("film between bursts was retired: live=%+v history=%+v", live, history)
	}
	// The film is not read again: after the grace it goes to the history.
	now = now.Add(45 * time.Second)
	showReport(20<<20, false)
	live, history := tracker.snapshot()
	if len(live) != 1 || live[0].Title != "Show" || len(history) != 1 || history[0].Title != "Film" {
		t.Fatalf("stopped film was not retired: live=%+v history=%+v", live, history)
	}
}

func TestSameShowNeedsTwoEpisodesOfOneSeries(t *testing.T) {
	episode := func(kind, id, title string) PlaybackSession {
		return PlaybackSession{Kind: kind, IMDb: id, Title: title}
	}
	cases := []struct {
		name string
		a, b PlaybackSession
		want bool
	}{
		{"same imdb", episode("series", "tt1", "Show"), episode("series", "tt1", "Show"), true},
		{"no id, same title", episode("series", "", "Show"), episode("series", "", "show"), true},
		{"no id, other title", episode("series", "", "Show"), episode("series", "", "Other"), false},
		{"tmdb film and series share a number", episode("movie", "tmdb:42", "Film"), episode("series", "tmdb:42", "Show"), false},
		{"one id missing", episode("series", "tt1", "Show"), episode("series", "", "Show"), false},
	}
	for _, c := range cases {
		if got := sameShow(c.a, c.b); got != c.want {
			t.Errorf("%s: sameShow = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRenamedViewerKeepsOneHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	tracker.now = func() time.Time { return now }
	tracker.loaded = true
	tracker.history = []PlaybackSession{
		{ID: "a", Viewer: "Main 2", Profile: "main", Title: "Sæt pris på Danmark", StartedAt: now.Add(-2 * time.Hour)},
		{ID: "b", Viewer: "main 2", Profile: "main", Title: "Huset på Christianshavn", StartedAt: now.Add(-time.Hour)},
		{ID: "c", Viewer: "Liv", Profile: "kids", Title: "Frost", StartedAt: now.Add(-time.Hour)},
	}
	if changed := tracker.renameViewer("", "Main 2", "Far"); changed != 2 {
		t.Fatalf("changed = %d, want 2", changed)
	}
	if changed := tracker.renameViewer("", "FAR", "Far"); changed != 0 {
		t.Fatalf("same name changed %d rows", changed)
	}
	if changed := tracker.renameViewer("", "Nobody", "Far"); changed != 0 {
		t.Fatalf("unknown name changed %d rows", changed)
	}
	reloaded := newPlaybackTracker(path)
	reloaded.now = tracker.now
	_, history := reloaded.snapshot()
	names := map[string]int{}
	for _, session := range history {
		names[session.Viewer]++
	}
	if names["Far"] != 2 || names["Liv"] != 1 || len(history) != 3 {
		t.Fatalf("saved history = %+v", history)
	}
}
