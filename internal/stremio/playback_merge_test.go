package stremio

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func playbackTestRequest(addr, ua string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/usenet/choice/video.mkv", nil)
	req.RemoteAddr = addr + ":44321"
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	return req
}

func TestSnapshotMergesSameWatchLiveSessions(t *testing.T) {
	baseTime := time.Date(2026, 12, 5, 21, 13, 0, 0, time.UTC)
	now := baseTime
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	sharedAdult := requestViewer{Profile: "main"}
	filmA := playbackInfo{
		Kind:      "movie",
		Title:     "Bridesmaids",
		Year:      2011,
		IMDb:      "tt1478338",
		Release:   "Bridesmaids.2011.1080p.WEB-DL",
		Source:    "Usenet",
		Quality:   "1080p",
		SizeBytes: 100 << 20,
	}
	filmB := playbackInfo{
		Kind:      "movie",
		Title:     "Bridesmaids (2011)", // different display title, same IMDb
		Year:      2011,
		IMDb:      "tt1478338",
		Release:   "Bridesmaids.2011.2160p.WEB-DL.HDR",
		Source:    "Usenet",
		Quality:   "4K HDR",
		SizeBytes: 200 << 20,
	}

	// Earlier stream started 21:13 from Android, reaches 53% and pauses.
	reqOld := playbackTestRequest("203.0.113.10", "Dalvik/2.1.0 (Linux; U; Android 14)")
	reportOld := tracker.begin("main||usenet/choice-old", sharedAdult, filmA, reqOld, 33<<20)
	now = baseTime.Add(58 * time.Minute) // 22:11
	reportOld(20<<20, false)             // position = 53 MiB (53%)

	// Second person watching a different movie at the same time.
	otherViewer := requestViewer{Name: "Mads", Profile: "main"}
	otherFilm := playbackInfo{Kind: "movie", Title: "The Matrix", IMDb: "tt0133093", Source: "Bibliotek", SizeBytes: 100 << 20}
	now = baseTime.Add(59 * time.Minute) // 22:12
	reportOther := tracker.begin("main|Mads|play/file-matrix", otherViewer, otherFilm, playbackTestRequest("198.51.100.20", "Stremio/4.4"), 0)
	reportOther(10<<20, false)

	// New stream for Bridesmaids opened 22:13 from okhttp, actively playing at 92%.
	now = baseTime.Add(time.Hour) // 22:13
	reqNew := playbackTestRequest("203.0.113.10", "okhttp/4.12.0")
	reportNew := tracker.begin("main||usenet/choice-new", sharedAdult, filmB, reqNew, 154<<20)
	reportNew(10<<20, false)
	now = now.Add(10 * time.Second)
	reportNew(30<<20, false) // +20 MiB over 10s -> 16 MiB*8/10 = 16,777,216 bps; position = 184 MiB (92%)
	expectedBps := int64(float64(20<<20) * 8 / 10)

	live, history := tracker.snapshot()
	if len(history) != 0 {
		t.Fatalf("history = %+v, want empty", history)
	}
	if len(live) != 2 {
		t.Fatalf("len(live) = %d, want 2 (Bridesmaids merged + Matrix): %+v", len(live), live)
	}

	// Sorted newest StartedAt first: Matrix started at 22:12, merged Bridesmaids started at 21:13.
	if live[0].Title != "The Matrix" {
		t.Fatalf("live[0].Title = %q, want The Matrix (started 22:12)", live[0].Title)
	}
	got := live[1]
	if got.ID != "main||usenet/choice-new" {
		t.Errorf("ID = %q, want main||usenet/choice-new", got.ID)
	}
	if got.Release != filmB.Release || got.Quality != filmB.Quality || got.Device != "Nuvio / Android" {
		t.Errorf("base fields = (release=%q quality=%q device=%q), want (%q %q Nuvio / Android)", got.Release, got.Quality, got.Device, filmB.Release, filmB.Quality)
	}
	if got.PositionBytes != 184<<20 || got.SizeBytes != 200<<20 {
		t.Errorf("position/size = %d/%d, want %d/%d", got.PositionBytes, got.SizeBytes, 184<<20, 200<<20)
	}
	if !got.StartedAt.Equal(baseTime) {
		t.Errorf("StartedAt = %v, want earliest %v", got.StartedAt, baseTime)
	}
	if !got.LastActivity.Equal(now) {
		t.Errorf("LastActivity = %v, want latest %v", got.LastActivity, now)
	}
	if got.State != "playing" {
		t.Errorf("State = %q, want playing", got.State)
	}
	if got.BytesSent != 50<<20 {
		t.Errorf("BytesSent = %d, want %d", got.BytesSent, 50<<20)
	}
	if got.BitsPerSecond != expectedBps {
		t.Errorf("BitsPerSecond = %d, want %d", got.BitsPerSecond, expectedBps)
	}
}

func TestSnapshotMergeSumsBitrateAndHonorsAnyPlayingMember(t *testing.T) {
	baseTime := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	now := baseTime
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "Eva", Profile: "main"}
	info := playbackInfo{Kind: "movie", Title: "Arrival", IMDb: "tt2543164", Source: "Usenet", SizeBytes: 100 << 20}
	req := playbackTestRequest("203.0.113.5", "Nuvio/1.0")

	// Stream A: stays open, last active at T+10s -> at T+30s (20s old, open=1) still "playing".
	reportA := tracker.begin("main|Eva|usenet/a", viewer, info, req, 0)
	reportA(2<<20, false)
	now = baseTime.Add(10 * time.Second)
	reportA(12<<20, false) // +10 MiB in 10s
	bpsA := int64(float64(10<<20) * 8 / 10)

	// Stream B: starts at T+5s, sends two chunks, and is open at T+15s -> both playing!
	now = baseTime.Add(5 * time.Second)
	reportB := tracker.begin("main|Eva|usenet/b", viewer, info, req, 20<<20)
	reportB(4<<20, false)
	now = baseTime.Add(15 * time.Second)
	reportB(24<<20, false) // +20 MiB in 10s
	bpsB := int64(float64(20<<20) * 8 / 10)

	live, _ := tracker.snapshot()
	if len(live) != 1 {
		t.Fatalf("len(live) = %d, want 1", len(live))
	}
	if live[0].State != "playing" {
		t.Fatalf("State = %q, want playing", live[0].State)
	}
	if live[0].BitsPerSecond != bpsA+bpsB {
		t.Errorf("BitsPerSecond = %d, want sum %d", live[0].BitsPerSecond, bpsA+bpsB)
	}
	if live[0].BytesSent != 36<<20 {
		t.Errorf("BytesSent = %d, want %d", live[0].BytesSent, 36<<20)
	}

	// Now close Stream B at T+15s and advance to T+30s:
	// Stream B is closed (open=0) and 15s idle (>= playbackPausedAfter/3 = 10s) -> "paused",
	// yet Stream B has a MORE RECENT LastActivity (T+15s) than Stream A (T+10s).
	// Stream A is open (open=1) and 20s idle (< playbackPausedAfter = 30s) -> "playing".
	reportB(24<<20, true)
	now = baseTime.Add(30 * time.Second)

	live, _ = tracker.snapshot()
	if len(live) != 1 {
		t.Fatalf("len(live) = %d, want 1", len(live))
	}
	if live[0].ID != "main|Eva|usenet/b" {
		t.Errorf("base ID = %q, want main|Eva|usenet/b (most recently active)", live[0].ID)
	}
	if live[0].State != "playing" {
		t.Errorf("State = %q, want playing (member A is still playing)", live[0].State)
	}
	if live[0].BitsPerSecond != bpsA {
		t.Errorf("BitsPerSecond = %d, want %d (stream A only)", live[0].BitsPerSecond, bpsA)
	}
}

func TestSnapshotMergesByTitleWhenIMDbMissingAndSeparatesDistinctWatches(t *testing.T) {
	now := time.Date(2026, 12, 5, 19, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	start := func(key string, viewer requestViewer, addr string, info playbackInfo) {
		r := tracker.begin(key, viewer, info, playbackTestRequest(addr, "VLC/3.0"), 0)
		r(2<<20, false)
	}

	// Two streams without IMDb, same title -> should merge into 1.
	start("share-1", requestViewer{Profile: "main"}, "203.0.113.1", playbackInfo{Kind: "movie", Title: "Home Video", Source: "Delt Plex"})
	now = now.Add(time.Second)
	start("share-2", requestViewer{Profile: "main"}, "203.0.113.1", playbackInfo{Kind: "movie", Title: "Home Video", Source: "Delt Plex"})

	// Same title without IMDb, different address -> must NOT merge.
	start("share-other-ip", requestViewer{Profile: "main"}, "203.0.113.2", playbackInfo{Kind: "movie", Title: "Home Video", Source: "Delt Plex"})

	// Same address, different viewer -> must NOT merge.
	start("share-other-viewer", requestViewer{Name: "Liv", Profile: "main"}, "203.0.113.1", playbackInfo{Kind: "movie", Title: "Home Video", Source: "Delt Plex"})

	// Same address, different profile -> must NOT merge.
	start("share-other-profile", requestViewer{Profile: "kids"}, "203.0.113.1", playbackInfo{Kind: "movie", Title: "Home Video", Source: "Delt Plex"})

	// Same person/address, series: two streams for S01E02 merge, S01E03 and S02E02 stay separate.
	ep1a := playbackInfo{Kind: "series", Title: "Bluey", IMDb: "tt7678620", Season: 1, Episode: 2, Source: "Usenet"}
	ep1b := playbackInfo{Kind: "series", Title: "Bluey", IMDb: "tt7678620", Season: 1, Episode: 2, Source: "Usenet"}
	epNext := playbackInfo{Kind: "series", Title: "Bluey", IMDb: "tt7678620", Season: 1, Episode: 3, Source: "Usenet"}
	epSeason2 := playbackInfo{Kind: "series", Title: "Bluey", IMDb: "tt7678620", Season: 2, Episode: 2, Source: "Usenet"}

	start("ep-1a", requestViewer{Name: "Liv", Profile: "kids"}, "203.0.113.1", ep1a)
	now = now.Add(time.Second)
	start("ep-1b", requestViewer{Name: "Liv", Profile: "kids"}, "203.0.113.1", ep1b)
	start("ep-next", requestViewer{Name: "Liv", Profile: "kids"}, "203.0.113.1", epNext)
	start("ep-s2", requestViewer{Name: "Liv", Profile: "kids"}, "203.0.113.1", epSeason2)

	// Same IMDb & viewer & address, different Kind -> must NOT merge.
	start("kind-movie", requestViewer{Name: "Liv", Profile: "kids"}, "203.0.113.1", playbackInfo{Kind: "movie", Title: "Bluey", IMDb: "tt7678620", Season: 1, Episode: 2, Source: "Usenet"})

	live, _ := tracker.snapshot()
	// Expected groups:
	// 1. share-1 + share-2 (merged)
	// 2. share-other-ip
	// 3. share-other-viewer
	// 4. share-other-profile
	// 5. ep-1a + ep-1b (merged)
	// 6. ep-next
	// 7. ep-s2
	// 8. kind-movie
	if len(live) != 8 {
		t.Fatalf("len(live) = %d, want 8: %+v", len(live), live)
	}
	for _, s := range live {
		if s.ID == "share-2" && s.BytesSent != 4<<20 {
			t.Errorf("merged title-fallback BytesSent = %d, want %d", s.BytesSent, 4<<20)
		}
		if s.ID == "ep-1b" && s.BytesSent != 4<<20 {
			t.Errorf("merged episode BytesSent = %d, want %d", s.BytesSent, 4<<20)
		}
	}
}

func TestHistoryMergesWithinThreeHoursAndRespectsBoundary(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 18, 0, 0, 0, time.UTC)
	now := t0
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Profile: "main"}
	reqA := playbackTestRequest("203.0.113.10", "Dalvik/2.1.0 (Android)")
	reqB := playbackTestRequest("203.0.113.10", "okhttp/4.12.0")

	infoA := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Release: "Bridesmaids.1080p", Quality: "1080p", Source: "Usenet", SizeBytes: 100 << 20}
	infoB := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Release: "Bridesmaids.2160p", Quality: "4K", Source: "Usenet", SizeBytes: 200 << 20}
	infoC := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Release: "Bridesmaids.720p", Quality: "720p", Source: "Usenet", SizeBytes: 80 << 20}

	// Session 1: 18:00 -> 19:00, expires at 19:15.
	r1 := tracker.begin("main||usenet/1", viewer, infoA, reqA, 30<<20)
	now = t0.Add(time.Hour) // 19:00
	r1(20<<20, true)        // pos 50 MiB, sent 20 MiB
	now = t0.Add(time.Hour + playbackEndAfter + time.Minute)
	_, hist1 := tracker.snapshot()
	if len(hist1) != 1 {
		t.Fatalf("after session 1: len(history) = %d, want 1", len(hist1))
	}
	firstEndedSnapshot := *hist1[0].EndedAt

	// Session 2: starts 2h59m59s after Session 1 ended (21:59:59 -> 22:30:00) -> MUST merge!
	now = t0.Add(time.Hour + playbackHistoryMergeWindow - time.Second) // 21:59:59
	r2 := tracker.begin("main||usenet/2", viewer, infoB, reqB, 150<<20)
	end2 := t0.Add(4*time.Hour + 30*time.Minute) // 22:30:00
	now = end2
	r2(34<<20, true) // pos 184 MiB, sent 34 MiB

	now = end2.Add(playbackEndAfter + time.Minute)
	_, hist2 := tracker.snapshot()
	if len(hist2) != 1 {
		t.Fatalf("after session 2 (<3h gap): len(history) = %d, want 1: %+v", len(hist2), hist2)
	}
	merged := hist2[0]
	if !merged.StartedAt.Equal(t0) {
		t.Errorf("StartedAt = %v, want %v", merged.StartedAt, t0)
	}
	if merged.EndedAt == nil || !merged.EndedAt.Equal(end2) || !merged.LastActivity.Equal(end2) {
		t.Errorf("EndedAt/LastActivity = %v / %v, want %v", merged.EndedAt, merged.LastActivity, end2)
	}
	if merged.PositionBytes != 184<<20 || merged.SizeBytes != 200<<20 || merged.Release != infoB.Release || merged.Quality != infoB.Quality {
		t.Errorf("merged later fields = pos:%d size:%d rel:%q qual:%q", merged.PositionBytes, merged.SizeBytes, merged.Release, merged.Quality)
	}
	if merged.BytesSent != 54<<20 {
		t.Errorf("BytesSent = %d, want %d", merged.BytesSent, 54<<20)
	}
	// Earlier snapshot's EndedAt pointer must not have been mutated.
	if !(*hist1[0].EndedAt).Equal(firstEndedSnapshot) {
		t.Errorf("previous snapshot EndedAt was mutated: got %v, want %v", *hist1[0].EndedAt, firstEndedSnapshot)
	}

	// Session 3: starts EXACTLY 3 hours after Session 2 ended -> must NOT merge (new row)!
	start3 := end2.Add(playbackHistoryMergeWindow)
	now = start3
	r3 := tracker.begin("main||usenet/3", viewer, infoC, reqB, 0)
	end3 := start3.Add(30 * time.Minute)
	now = end3
	r3(10<<20, true)

	now = end3.Add(playbackEndAfter + time.Minute)
	_, hist3 := tracker.snapshot()
	if len(hist3) != 2 {
		t.Fatalf("after session 3 (exact 3h gap): len(history) = %d, want 2: %+v", len(hist3), hist3)
	}
	if hist3[0].Release != infoC.Release || !hist3[0].StartedAt.Equal(start3) {
		t.Errorf("newest history row = %+v, want session 3", hist3[0])
	}
	if hist3[1].Release != infoB.Release || !hist3[1].StartedAt.Equal(t0) {
		t.Errorf("older history row = %+v, want merged sessions 1+2", hist3[1])
	}

	// Session 4: starts 30 min after Session 3 ended -> merges into Session 3 (the newest row), not 1+2.
	now = end3.Add(30 * time.Minute)
	r4 := tracker.begin("main||usenet/4", viewer, infoB, reqB, 50<<20)
	end4 := now.Add(20 * time.Minute)
	now = end4
	r4(15<<20, true)

	now = end4.Add(playbackEndAfter + time.Minute)
	_, hist4 := tracker.snapshot()
	if len(hist4) != 2 {
		t.Fatalf("after session 4: len(history) = %d, want 2", len(hist4))
	}
	if hist4[0].BytesSent != 25<<20 || !hist4[0].StartedAt.Equal(start3) || !hist4[0].EndedAt.Equal(end4) {
		t.Errorf("merged row 0 = %+v, want 25 MiB [%v..%v]", hist4[0], start3, end4)
	}
	if hist4[1].BytesSent != 54<<20 {
		t.Errorf("older row 1 unexpectedly modified: %+v", hist4[1])
	}
}

func TestHistoryMergesOverlappingAndOutOfOrderExpirations(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 21, 0, 0, 0, time.UTC)
	now := t0
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Name: "Jonas", Profile: "main"}
	req := playbackTestRequest("203.0.113.42", "okhttp/4.12.0")
	infoEarly := playbackInfo{Kind: "movie", Title: "Dune", IMDb: "tt1160419", Release: "Dune.1080p", Quality: "1080p", Source: "Usenet", SizeBytes: 100 << 20}
	infoLate := playbackInfo{Kind: "movie", Title: "Dune", IMDb: "tt1160419", Release: "Dune.2160p", Quality: "4K", Source: "Usenet", SizeBytes: 200 << 20}

	// Early stream starts at 21:00, stops reading at 21:30, but TCP socket stays open until 22:05.
	reportEarly := tracker.begin("main|Jonas|usenet/early", viewer, infoEarly, req, 0)
	now = t0.Add(30 * time.Minute) // 21:30
	reportEarly(20<<20, false)

	// Late stream starts at 21:20 (overlaps!), reads until 21:45, and closes immediately.
	now = t0.Add(20 * time.Minute)
	reportLate := tracker.begin("main|Jonas|usenet/late", viewer, infoLate, req, 100<<20)
	endLate := t0.Add(45 * time.Minute) // 21:45
	now = endLate
	reportLate(30<<20, true) // pos 130 MiB

	// At 22:00: late stream expires first into history; early stream is still open!
	now = t0.Add(time.Hour) // 22:00
	live, hist := tracker.snapshot()
	if len(live) != 1 || len(hist) != 1 {
		t.Fatalf("at 22:00: live=%d history=%d, want 1 and 1", len(live), len(hist))
	}

	// At 22:05: early stream finally closes with LastActivity still at 21:30, then expires.
	now = t0.Add(65 * time.Minute)
	reportEarly(20<<20, true)
	live, hist = tracker.snapshot()
	if len(live) != 0 || len(hist) != 1 {
		t.Fatalf("after early expires: live=%d history=%d, want 0 and 1", len(live), len(hist))
	}
	got := hist[0]
	if !got.StartedAt.Equal(t0) {
		t.Errorf("StartedAt = %v, want earliest %v", got.StartedAt, t0)
	}
	if got.EndedAt == nil || !got.EndedAt.Equal(endLate) || !got.LastActivity.Equal(endLate) {
		t.Errorf("EndedAt/LastActivity = %v / %v, want latest %v", got.EndedAt, got.LastActivity, endLate)
	}
	// Late stream ended later (21:45 > 21:30), so its Release/Quality/PositionBytes win even though early expired second.
	if got.Release != infoLate.Release || got.Quality != infoLate.Quality || got.PositionBytes != 130<<20 {
		t.Errorf("later session fields lost on out-of-order expiry: %+v", got)
	}
	if got.BytesSent != 50<<20 {
		t.Errorf("BytesSent = %d, want %d", got.BytesSent, 50<<20)
	}
}

func TestHistoryNeverMergesDifferentPeopleEpisodesOrAddresses(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 20, 0, 0, 0, time.UTC)
	now := t0
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	finish := func(key string, viewer requestViewer, addr string, info playbackInfo) {
		r := tracker.begin(key, viewer, info, playbackTestRequest(addr, "Stremio/4.4"), 0)
		now = now.Add(time.Minute)
		r(5<<20, true)
	}

	movie := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Source: "Usenet", SizeBytes: 100 << 20}
	ep1 := playbackInfo{Kind: "series", Title: "Succession", IMDb: "tt7660850", Season: 1, Episode: 1, Source: "Usenet", SizeBytes: 100 << 20}
	ep2 := playbackInfo{Kind: "series", Title: "Succession", IMDb: "tt7660850", Season: 1, Episode: 2, Source: "Usenet", SizeBytes: 100 << 20}

	// Same movie, shared adult link, two different IP addresses.
	finish("ip1", requestViewer{Profile: "main"}, "203.0.113.1", movie)
	finish("ip2", requestViewer{Profile: "main"}, "203.0.113.2", movie)

	// Same movie, same IP address, two different named viewers.
	finish("alice", requestViewer{Name: "Alice", Profile: "main"}, "203.0.113.1", movie)
	finish("bob", requestViewer{Name: "Bob", Profile: "main"}, "203.0.113.1", movie)

	// Same movie, same IP, different profile.
	finish("kids", requestViewer{Profile: "kids"}, "203.0.113.1", movie)

	// Same viewer & IP, consecutive episodes of same series.
	finish("ep1", requestViewer{Name: "Alice", Profile: "main"}, "203.0.113.1", ep1)
	finish("ep2", requestViewer{Name: "Alice", Profile: "main"}, "203.0.113.1", ep2)

	now = now.Add(playbackEndAfter + time.Minute)
	live, history := tracker.snapshot()
	if len(live) != 0 {
		t.Fatalf("len(live) = %d, want 0", len(live))
	}
	if len(history) != 7 {
		t.Fatalf("len(history) = %d, want 7 (none should merge): %+v", len(history), history)
	}
}

func TestFlushMergesConcurrentSameWatchAndPersists(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 21, 0, 0, 0, time.UTC)
	now := t0
	path := filepath.Join(t.TempDir(), "playback-history.json")
	tracker := newPlaybackTracker(path)
	tracker.now = func() time.Time { return now }

	viewer := requestViewer{Profile: "main"}
	req := playbackTestRequest("203.0.113.9", "okhttp/4.12.0")
	infoA := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Release: "Rel.A", Quality: "1080p", Source: "Usenet", SizeBytes: 100 << 20}
	infoB := playbackInfo{Kind: "movie", Title: "Bridesmaids", IMDb: "tt1478338", Release: "Rel.B", Quality: "4K", Source: "Usenet", SizeBytes: 200 << 20}

	r1 := tracker.begin("main||usenet/a", viewer, infoA, req, 0)
	now = t0.Add(15 * time.Minute)
	r1(10<<20, false)

	now = t0.Add(20 * time.Minute)
	r2 := tracker.begin("main||usenet/b", viewer, infoB, req, 50<<20)
	end2 := t0.Add(40 * time.Minute)
	now = end2
	r2(25<<20, false)

	tracker.flush()

	reloaded := newPlaybackTracker(path)
	reloaded.now = func() time.Time { return end2 }
	live, history := reloaded.snapshot()
	if len(live) != 0 || len(history) != 1 {
		t.Fatalf("after flush+reload: live=%d history=%d (%+v)", len(live), len(history), history)
	}
	got := history[0]
	if !got.StartedAt.Equal(t0) || got.EndedAt == nil || !got.EndedAt.Equal(end2) || got.Release != "Rel.B" || got.Quality != "4K" || got.BytesSent != 35<<20 {
		t.Fatalf("flushed merged entry = %+v", got)
	}
}
