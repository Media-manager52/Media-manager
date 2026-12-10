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
	if got := u.pickNextEpisodeChoice(streams, "media-manager-720p"); got != one {
		t.Fatalf("no group match: %q", got)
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
	a, _ := prewarmAddon(t)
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
		a.usenet.noteProgress(choiceID, tracker, key)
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
	u.choices[pack] = choiceInfo{title: "Show.S01.1080p-B", target: next, seasonPack: true}
	u.choices[other] = choiceInfo{title: "Show.S01.720p-C", target: next, seasonPack: true}
	u.mu.Unlock()
	card := func(id, group string) map[string]any {
		return map[string]any{"name": "1080p", "url": "https://x/t/usenet/" + id, "behaviorHints": map[string]any{"bingeGroup": group}}
	}
	streams := []map[string]any{card(single, "media-manager-1080p"), card(pack, "media-manager-1080p"), card(other, "media-manager-720p")}
	if got := u.pickNextEpisodeChoice(streams, "media-manager-1080p"); got != pack {
		t.Fatalf("picked %q, want the season pack in the autoplay group", got)
	}
	// Without a pack in the group the group's single episode keeps autoplay.
	if got := u.pickNextEpisodeChoice(streams[:1:1], "media-manager-1080p"); got != single {
		t.Fatalf("picked %q", got)
	}
	// Outside the group a season pack beats a single episode.
	if got := u.pickNextEpisodeChoice([]map[string]any{card(single, "x"), card(other, "y")}, "media-manager-1080p"); got != other {
		t.Fatalf("picked %q, want the season pack", got)
	}
}
