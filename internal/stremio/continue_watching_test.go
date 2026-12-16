package stremio

import (
	"fmt"
	"testing"
	"time"
)

func newHistoryTracker() *playbackTracker {
	return &playbackTracker{now: time.Now}
}

func continueSession(kind, imdb, title, profile string, position, size int64, at time.Time) PlaybackSession {
	ended := at
	return PlaybackSession{
		Kind: kind, IMDb: imdb, Title: title, Profile: profile,
		PositionBytes: position, SizeBytes: size,
		StartedAt: at.Add(-time.Hour), LastActivity: at, EndedAt: &ended,
	}
}

func TestContinueWatchingSelectorOrdersNewestFirst(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sessions := []PlaybackSession{
		continueSession("movie", "tt0000002", "Older", "main", 500, 1000, base.Add(-2*time.Hour)),
		continueSession("movie", "tt0000001", "Newest", "main", 500, 1000, base),
		continueSession("movie", "tt0000003", "Middle", "main", 500, 1000, base.Add(-time.Hour)),
	}
	entries := continueWatchingEntriesFromSessions(sessions, false)
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	for index, want := range []string{"tt0000001", "tt0000003", "tt0000002"} {
		if entries[index].imdb != want {
			t.Fatalf("entries[%d] = %s, want %s (%+v)", index, entries[index].imdb, want, entries)
		}
	}
}

func TestContinueWatchingSelectorUsesTwoToNinetyFivePercentBounds(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		position int64
		want     bool
	}{
		{"not started", 0, false},
		{"below 2 percent", 19, false},
		{"at 2 percent", 20, true},
		{"at 95 percent", 950, true},
		{"above 95 percent", 951, false},
		{"finished", 1000, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sessions := []PlaybackSession{
				continueSession("movie", "tt0000001", "Film", "main", tc.position, 1000, base),
			}
			entries := continueWatchingEntriesFromSessions(sessions, false)
			if got := len(entries) == 1; got != tc.want {
				t.Fatalf("listed = %v, want %v (%+v)", got, tc.want, entries)
			}
		})
	}
}

func TestContinueWatchingSelectorEmptyAndFinished(t *testing.T) {
	if entries := continueWatchingEntriesFromSessions(nil, false); len(entries) != 0 {
		t.Fatalf("nil history = %+v, want empty", entries)
	}
	if entries := continueWatchingEntriesFromSessions([]PlaybackSession{}, true); len(entries) != 0 {
		t.Fatalf("empty history = %+v, want empty", entries)
	}
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	finished := []PlaybackSession{
		continueSession("movie", "tt0000001", "Done film", "main", 1000, 1000, base),
		continueSession("series", "tt0000002", "Done episode", "main", 999, 1000, base),
	}
	if entries := continueWatchingEntriesFromSessions(finished, false); len(entries) != 0 {
		t.Fatalf("finished titles = %+v, want empty", entries)
	}
}

func TestContinueWatchingSelectorIsolatesProfiles(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sessions := []PlaybackSession{
		continueSession("movie", "tt0000001", "Main film", "main", 500, 1000, base),
		continueSession("movie", "tt0000002", "Kids film", "kids", 500, 1000, base.Add(time.Minute)),
		continueSession("movie", "tt0000003", "Teen film", "teen", 500, 1000, base.Add(2*time.Minute)),
	}

	mainEntries := continueWatchingEntriesFromSessions(sessions, false)
	if len(mainEntries) != 1 || mainEntries[0].imdb != "tt0000001" {
		t.Fatalf("main entries = %+v, want only tt0000001", mainEntries)
	}
	kidsEntries := continueWatchingEntriesFromSessions(sessions, true)
	if len(kidsEntries) != 2 {
		t.Fatalf("kids entries = %+v, want tt0000002 and tt0000003", kidsEntries)
	}
	if kidsEntries[0].imdb != "tt0000003" || kidsEntries[1].imdb != "tt0000002" {
		t.Fatalf("kids entries order = %+v, want newest first", kidsEntries)
	}
	for _, entry := range kidsEntries {
		if entry.imdb == "tt0000001" {
			t.Fatalf("kids profile saw another profile's title: %+v", entry)
		}
	}
}

func TestContinueWatchingSelectorCapsAtTwelve(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sessions := make([]PlaybackSession, 0, 15)
	for index := 0; index < 15; index++ {
		sessions = append(sessions, continueSession(
			"movie", fmt.Sprintf("tt%07d", index+1), fmt.Sprintf("Title %d", index+1),
			"main", 500, 1000, base.Add(time.Duration(index)*time.Minute),
		))
	}
	entries := continueWatchingEntriesFromSessions(sessions, false)
	if len(entries) != continueWatchingLimit {
		t.Fatalf("entries = %d, want %d", len(entries), continueWatchingLimit)
	}
	if entries[0].imdb != "tt0000015" {
		t.Fatalf("entries[0] = %s, want newest tt0000015", entries[0].imdb)
	}
	if entries[len(entries)-1].imdb != "tt0000004" {
		t.Fatalf("last entry = %s, want tt0000004", entries[len(entries)-1].imdb)
	}
}

func TestContinueWatchingSelectorKeepsNewestSessionOfOneTitle(t *testing.T) {
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sessions := []PlaybackSession{
		continueSession("series", "tt0000001", "Old name", "main", 100, 1000, base),
		continueSession("series", "tt0000001", "New name", "main", 600, 1000, base.Add(time.Hour)),
	}
	entries := continueWatchingEntriesFromSessions(sessions, false)
	if len(entries) != 1 || entries[0].name != "New name" {
		t.Fatalf("entries = %+v, want the newest session", entries)
	}
}

func TestContinueWatchingManifestSmokeDisappearsWhenHistoryIsEmpty(t *testing.T) {
	mm, root := fixture(t)
	server, addon := newTestAddon(t, mm, root)
	tracker := newHistoryTracker()
	addon.playback = tracker

	// Warm the tracker once so a lazy load from disk/PostgreSQL cannot replace
	// the history this test sets afterwards.
	manifest, _ := fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	if contractCatalogIDs(t, manifest)[continueWatchingCatalogID] {
		t.Fatal("empty history listed the Fortsæt row")
	}

	tracker.mu.Lock()
	tracker.history = []PlaybackSession{
		continueSession("movie", "tt0133093", "The Matrix", "main", 500, 1000, time.Now().UTC()),
	}
	tracker.mu.Unlock()
	manifest, _ = fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	if !contractCatalogIDs(t, manifest)[continueWatchingCatalogID] {
		t.Fatal("Fortsæt row missing with unfinished history")
	}

	// The nightly maintenance prunes finished history; an empty history must
	// remove the whole row instead of leaving an empty catalog behind.
	tracker.mu.Lock()
	tracker.history = nil
	tracker.mu.Unlock()
	manifest, _ = fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	if contractCatalogIDs(t, manifest)[continueWatchingCatalogID] {
		t.Fatal("Fortsæt row still listed after history was emptied")
	}
}
