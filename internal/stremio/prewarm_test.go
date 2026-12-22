package stremio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func resetPrewarm(t *testing.T) {
	t.Helper()
	// A preparation from an earlier test may still hold the slot.
	waitFor(t, func() bool { return len(prewarmSlot) == 0 })
	listPrewarms.reset()
	nextEpisodePrewarms.reset()
}

// waitForPrewarmAtCleanup lets a preparation the test started finish before the
// test's directories are removed; it writes to them until it is done. Call it
// after the directories are made: cleanups run last first.
func waitForPrewarmAtCleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { waitFor(t, func() bool { return len(prewarmSlot) == 0 }) })
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func prewarmAddon(t *testing.T) (*addon, *atomic.Int32) {
	t.Helper()
	resetPrewarm(t)
	var calls atomic.Int32
	root := t.TempDir()
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = os.MkdirAll(filepath.Join(root, "nuvio", "Top"), 0755)
		_ = os.WriteFile(filepath.Join(root, "nuvio", "Top", "file.mkv"), []byte("0123456789"), 0644)
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/Top/file.mkv"}}`))
	}))
	t.Cleanup(mm.Close)
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken}, nil, cinemeta{})
	waitForPrewarmAtCleanup(t)
	return a, &calls
}

func TestStreamListPreparesTopCardOnceWhenNothingIsReady(t *testing.T) {
	a, calls := prewarmAddon(t)
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	a.usenet.choices[choiceID] = choiceInfo{target: movie, year: 1999, indexer: "A", title: "Top.1999.1080p.WEB-DL"}
	list := []map[string]any{{"name": "★ Anbefalet", "url": "https://x/" + testToken + "/usenet/" + choiceID}}
	a.usenet.prewarmList(movie, list)
	waitFor(t, func() bool { return a.usenet.isPrepared("Top.1999.1080p.WEB-DL") })
	if calls.Load() != 1 {
		t.Fatalf("preparations=%d", calls.Load())
	}
	// Reopening within the cooldown does not prepare again.
	a.usenet.prewarmList(movie, list)
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("reopen prepared again: %d", calls.Load())
	}
}

func TestStreamListDoesNotPrepareWhenSomethingCanStart(t *testing.T) {
	a, calls := prewarmAddon(t)
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	a.usenet.choices[choiceID] = choiceInfo{target: movie, year: 1999, indexer: "A", title: "Top.1999.1080p.WEB-DL"}
	usenetCard := map[string]any{"name": "★ Anbefalet", "url": "https://x/" + testToken + "/usenet/" + choiceID}
	for _, ready := range []map[string]any{
		{"name": "Media Manager", "url": "https://x/" + testToken + "/play/abc/Film.mkv"},
		{"name": "⚡ " + readyNow + " · 1080p", "url": "https://x/" + testToken + "/usenet/22222222-2222-4222-8222-222222222222"},
	} {
		a.usenet.pre = prewarmState{}
		a.usenet.prewarmList(movie, []map[string]any{ready, usenetCard})
	}
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("preparations=%d", calls.Load())
	}
}

func TestPrewarmBudgetIsDaily(t *testing.T) {
	budget := &prewarmBudget{limit: 2}
	day := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	first, second, third := budget.take(day), budget.take(day), budget.take(day)
	if !first || !second || third {
		t.Fatal("daily limit not applied")
	}
	if !budget.take(day.Add(24 * time.Hour)) {
		t.Fatal("limit did not reset the next day")
	}
}

func TestPickNextEpisodeChoiceFollowsBingeGroup(t *testing.T) {
	u := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{}).usenet
	one, two := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	streams := []map[string]any{
		{"name": "★ Anbefalet · 2160p", "url": "https://x/t/usenet/" + one, "behaviorHints": map[string]any{"bingeGroup": "media-manager-2160p"}},
		{"name": "1080p", "url": "https://x/t/usenet/" + two, "behaviorHints": map[string]any{"bingeGroup": "media-manager-1080p"}},
	}
	if got := u.pickNextEpisodeChoice(streams, "media-manager-1080p"); got != two {
		t.Fatalf("same group: %q", got)
	}
	if got := u.pickNextEpisodeChoice(streams, "media-manager-720p"); got != "" {
		t.Fatalf("preparing above 720p: %q", got)
	}
	if got := u.pickNextEpisodeChoice(streams, ""); got != one {
		t.Fatalf("no group: %q", got)
	}
	ready := append([]map[string]any{{"name": "⚡ " + readyNow, "url": "https://x/t/usenet/" + one}}, streams...)
	if got := u.pickNextEpisodeChoice(ready, "media-manager-1080p"); got != "" {
		t.Fatalf("ready list picked %q", got)
	}
}

func TestNextAiredEpisodeCrossesSeasonAndStopsAtUnaired(t *testing.T) {
	a := newAddon(config{}, nil, cinemeta{})
	a.metaCache.put("series:tt1", []byte(`{"meta":{"videos":[
		{"season":0,"episode":1,"released":"2020-01-01T00:00:00Z"},
		{"season":1,"episode":2,"released":"2020-01-08T00:00:00Z"},
		{"season":1,"episode":1,"released":"2020-01-01T00:00:00Z"},
		{"season":2,"episode":1,"released":"2021-01-01T00:00:00Z"},
		{"season":2,"episode":2,"released":"2099-01-01T00:00:00Z"}]}}`), time.Hour)
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	cases := map[[2]int]string{{1, 1}: "1:2", {1, 2}: "2:1", {2, 1}: ""}
	for current, want := range cases {
		next, ok := a.nextAiredEpisode(context.Background(), target{Kind: "series", IMDb: "tt1", Season: current[0], Episode: current[1]}, now)
		got := ""
		if ok {
			got = fmt.Sprintf("%d:%d", next.Season, next.Episode)
		}
		if got != want {
			t.Fatalf("after S%dE%d got %q want %q", current[0], current[1], got, want)
		}
	}
}

func TestProgressPastTwoThirdsPreparesNextEpisodeOnce(t *testing.T) {
	for _, readyFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("ReadyFirst=%t", readyFirst), func(t *testing.T) { checkNextEpisodeProgress(t, readyFirst) })
	}
}

func checkNextEpisodeProgress(t *testing.T, readyFirst bool) {
	a, _ := prewarmAddon(t)
	a.cfg.ReadyFirst = readyFirst
	episode := target{Kind: "series", IMDb: "tt1", Season: 1, Episode: 1}
	a.usenet.choices[choiceID] = choiceInfo{target: episode, year: 2020, indexer: "A", title: "Show.S01E01.1080p.WEB-DL"}
	tracker := newPlaybackTracker("")
	key := "main||usenet/" + choiceID
	tracker.sessions[key] = &liveSession{PlaybackSession: PlaybackSession{Kind: "series", SizeBytes: 1000, StartedAt: time.Now().Add(-time.Hour)}}
	set := func(position, sent int64) {
		tracker.sessions[key].PositionBytes, tracker.sessions[key].BytesSent = position, sent
		a.usenet.pre.mu.Lock()
		a.usenet.pre.checked = map[string]time.Time{}
		a.usenet.pre.mu.Unlock()
		a.usenet.noteProgress(choiceID, tracker, key, requestViewer{})
	}
	set(500, 500) // half way: nothing yet
	if a.usenet.pre.nextFired[choiceID] {
		t.Fatal("fired before two thirds")
	}
	set(700, 100) // a seek past two thirds without watching: nothing
	if a.usenet.pre.nextFired[choiceID] {
		t.Fatal("fired on a seek")
	}
	set(700, 700)
	a.usenet.pre.mu.Lock()
	defer a.usenet.pre.mu.Unlock()
	if !a.usenet.pre.nextFired[choiceID] {
		t.Fatal("did not fire at two thirds")
	}
}

func TestSeasonPackFinalePreparesTheNextSeason(t *testing.T) {
	resetPrewarm(t)
	const next = "22222222-2222-4222-8222-222222222222"
	m := &premeasureMM{releases: []usenetRelease{{ID: next, Title: "Show.S02E01.1080p.WEB-DL", Indexer: "A"}}}
	a := newPremeasureAddonKind(t, m, "en", "series")
	a.cfg.KidsMode = false
	a.metaCache.put("series:tt0000001", []byte(`{"meta":{"videos":[
		{"season":1,"episode":1,"released":"2020-01-01T00:00:00Z"},
		{"season":1,"episode":2,"released":"2020-01-08T00:00:00Z"},
		{"season":2,"episode":1,"released":"2021-01-01T00:00:00Z"}]}}`), time.Hour)
	finale := target{Kind: "series", IMDb: "tt0000001", Season: 1, Episode: 2}
	a.usenet.choices[choiceID] = choiceInfo{target: finale, year: 2020, indexer: "A", title: "Show.S01.1080p.WEB-DL", seasonPack: true}
	tracker := newPlaybackTracker("")
	key := "main||usenet/" + choiceID
	tracker.sessions[key] = &liveSession{PlaybackSession: PlaybackSession{Kind: "series", SizeBytes: 1000, PositionBytes: 800, BytesSent: 800, StartedAt: time.Now().Add(-time.Hour)}}
	a.usenet.noteProgress(choiceID, tracker, key, requestViewer{})
	waitFor(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return len(m.prepares) == 1 && m.prepares[0] == next
	})
}

func TestNothingToPrepareWhenSomethingStartsAtOnce(t *testing.T) {
	u := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{}).usenet
	one := "11111111-1111-4111-8111-111111111111"
	usenetCard := map[string]any{"name": "1080p", "url": "https://x/t/usenet/" + one}
	for _, ready := range []map[string]any{
		{"name": playLabel + " · 4K", "title": readyNow + " · Streamingtjeneste", "url": "https://x/t/usenet/22222222-2222-4222-8222-222222222222"},
		{"name": "Media Manager", "url": "https://x/t/play/abc/Show.mkv"},
		{"name": "Plex", "url": "https://x/t/share/a/b/Show.mkv"},
	} {
		if got := u.pickNextEpisodeChoice([]map[string]any{usenetCard, ready}, ""); got != "" {
			t.Fatalf("picked %q next to %v", got, ready)
		}
	}
}

func TestNextEpisodePrefersASeasonPack(t *testing.T) {
	u := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{}).usenet
	single, pack, other := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	next := target{Kind: "series", IMDb: "tt0000001", Season: 1, Episode: 2}
	u.mu.Lock()
	u.choices[single] = choiceInfo{title: "Show.S01E02.1080p-A", target: next}
	u.choices[pack] = choiceInfo{title: "Show.S01.1080p-B", target: next, seasonPack: true, preferredPack: true}
	u.choices[other] = choiceInfo{title: "Show.S01.720p-C", target: next, seasonPack: true, preferredPack: true}
	u.mu.Unlock()
	card := func(id, group string) map[string]any {
		return map[string]any{"name": "1080p", "url": "https://x/t/usenet/" + id, "behaviorHints": map[string]any{"bingeGroup": group}}
	}
	// The player plays the first card of its group: that is prepared.
	if got := u.pickNextEpisodeChoice([]map[string]any{card(pack, "g"), card(single, "g")}, "g"); got != pack {
		t.Fatalf("picked %q, want the group's first card, the pack", got)
	}
	if got := u.pickNextEpisodeChoice([]map[string]any{card(single, "g"), card(pack, "g")}, "g"); got != single {
		t.Fatalf("picked %q, want the group's first card", got)
	}
	// Outside the group a season pack beats a single episode.
	if got := u.pickNextEpisodeChoice([]map[string]any{card(single, "x"), card(other, "y")}, "g"); got != other {
		t.Fatalf("picked %q, want the season pack", got)
	}
}

func TestNextEpisodeSharesCooldownAcrossChoices(t *testing.T) {
	a, calls := prewarmAddon(t)
	a.cfg.ReadyFirst = true
	current := choiceInfo{target: target{Kind: "series", IMDb: "tt1", Season: 1, Episode: 1}, title: "Show.S01E01"}
	next := current.target
	next.Episode = 2
	a.metaCache.put("series:tt1", []byte(`{"meta":{"videos":[{"season":1,"episode":1,"released":"2020-01-01T00:00:00Z"},{"season":1,"episode":2,"released":"2020-01-02T00:00:00Z"}]}}`), time.Hour)
	for i, id := range []string{choiceID, "44444444-4444-4444-8444-444444444444"} {
		a.usenet.choices[id] = choiceInfo{target: next, indexer: "A", year: 2020, title: fmt.Sprintf("Show.S01E02.1080p.WEB-DL-G%d", i)}
		key := "series:" + next.stremioID()
		a.streamsMu.Lock()
		a.streamsCache[key] = streamCacheEntry{until: time.Now().Add(time.Hour), streams: []map[string]any{{"name": "1080p", "url": "https://x/" + testToken + "/usenet/" + id}}}
		a.streamsMu.Unlock()
		a.usenet.prewarmNextEpisode(current, requestViewer{})
		if calls.Load() != 1 {
			t.Fatalf("after search %d: %d preparations", i+1, calls.Load())
		}
	}
}

func TestBusySlotDoesNotSuppressLaterList(t *testing.T) {
	a, _ := prewarmAddon(t)
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	a.usenet.choices[choiceID] = choiceInfo{target: movie, title: "Top.1999.1080p.WEB-DL"}
	prewarmSlot <- struct{}{}
	defer func() { <-prewarmSlot }()
	a.usenet.prewarmList(movie, []map[string]any{{"url": "https://x/" + testToken + "/usenet/" + choiceID}})
	if !a.usenet.pre.claimTarget(movie, time.Now()) {
		t.Fatal("busy slot consumed target cooldown")
	}
}
