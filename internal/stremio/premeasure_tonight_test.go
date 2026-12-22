package stremio

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

type profileWatchlist map[string][]WatchItem

func (w profileWatchlist) Add(context.Context, string, WatchItem) error      { return nil }
func (w profileWatchlist) Remove(context.Context, string, string) error      { return nil }
func (w profileWatchlist) List(context.Context, string) ([]WatchItem, error) { return nil, nil }
func (w profileWatchlist) ProfileTitles(_ context.Context, profile string, limit int) ([]WatchItem, error) {
	return append([]WatchItem(nil), w[profile][:min(limit, len(w[profile]))]...), nil
}

func tonightAddon(t *testing.T, m *premeasureMM, items []catalogSnapshotItem) *addon {
	t.Helper()
	a := newPremeasureAddonKind(t, m, "en", "series")
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"kids-film": items}, byID: map[string]catalogSnapshotItem{}}
	for i := range items {
		if items[i].ReleaseInfo == "" {
			items[i].ReleaseInfo = "2026"
		}
		snapshot.byID[items[i].ID] = items[i]
	}
	a.snapshot.Store(snapshot)
	a.episodes = &episodeSchedule{shows: map[string]showSchedule{}, now: time.Now}
	return a
}

func (m *premeasureMM) snapshotSearch() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.searches...)
}

func (m *premeasureMM) snapshotPrepares() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.prepares...)
}

func waitForTonight(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for tonight premeasure")
}

// waitForTonightIdle waits until the queued tonight premeasure run has
// released its gate, so the background goroutine is done writing state files
// before the test's temporary directories are removed.
func waitForTonightIdle(t *testing.T, a *addon) {
	t.Helper()
	waitForTonight(t, func() bool {
		if a.premeasureGate.TryLock() {
			a.premeasureGate.Unlock()
			return true
		}
		return false
	})
}

func TestPremeasureTonightQueuesOnlyTonightWatchlistEpisodes(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Show.S02E05.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := tonightAddon(t, m, []catalogSnapshotItem{
		{ID: "tt0000001", Type: "series", Name: "I aften"},
		{ID: "tt0000002", Type: "series", Name: "I morgen"},
		{ID: "tt0000003", Type: "series", Name: "Ikke på listen"},
	})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 2, Episode: 5, AirDate: "2026-12-16"}}
	a.episodes.shows["tt0000002"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 2, AirDate: "2026-12-17"}}
	a.episodes.shows["tt0000003"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.watchlist = profileWatchlist{"kids": {
		{IMDb: "tt0000001", Kind: "series", Title: "I aften"},
		{IMDb: "tt0000002", Kind: "series", Title: "I morgen"},
	}}
	server := &Server{profiles: []*addon{a}, premeasureTonightClock: func() time.Time { return now }}
	result, err := server.PremeasureTonight(context.Background())
	if err != nil || result.Status != PremeasureTonightQueued || result.Queued != 1 {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	waitForTonight(t, func() bool { return len(m.snapshotPrepares()) == 1 })
	waitForTonight(t, func() bool {
		a.usenet.premeasured.mu.Lock()
		defer a.usenet.premeasured.mu.Unlock()
		return len(a.usenet.premeasured.checked) > 0
	})
	searches := m.snapshotSearch()
	if len(searches) == 0 || len(m.snapshotPrepares()) != 1 {
		t.Fatalf("searched %v prepared %v, want one tonight watchlist episode", searches, m.snapshotPrepares())
	}
	for _, search := range searches {
		if search != "tt0000001:2:5" {
			t.Fatalf("searched %v, want only tt0000001:2:5 (tonight's watchlist episode)", searches)
		}
	}
	waitForTonightIdle(t, a)
}

func TestPremeasureTonightRespectsExploreBudget(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idWeb, Title: "Show.2026.1080p.WEB-DL-W", Indexer: "One"}},
		audio:    map[string][]string{idWeb: {"en"}},
	}
	a := tonightAddon(t, m, []catalogSnapshotItem{
		{ID: "tt0000001", Type: "series", Name: "Første"},
		{ID: "tt0000002", Type: "series", Name: "Anden"},
	})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.episodes.shows["tt0000002"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.watchlist = profileWatchlist{"kids": {
		{IMDb: "tt0000001", Kind: "series", Title: "Første"},
		{IMDb: "tt0000002", Kind: "series", Title: "Anden"},
	}}
	a.usenet.exploreLeft.Store(1)
	server := &Server{profiles: []*addon{a}, premeasureTonightClock: func() time.Time { return now }}
	result, err := server.PremeasureTonight(context.Background())
	if err != nil || result.Status != PremeasureTonightQueued || result.Queued != 2 {
		t.Fatalf("result = %+v err=%v", result, err)
	}
	waitForTonight(t, func() bool {
		a.usenet.premeasured.mu.Lock()
		defer a.usenet.premeasured.mu.Unlock()
		return len(a.usenet.premeasured.checked) == 2
	})
	if len(m.snapshotPrepares()) != 1 || a.usenet.exploreLeft.Load() != 0 {
		t.Fatalf("prepares = %v budget = %d, want one explored upload within the budget", m.snapshotPrepares(), a.usenet.exploreLeft.Load())
	}
	waitForTonightIdle(t, a)
}

func TestPremeasureTonightIsANoOpWhilePlaybackShieldIsActive(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Show.S01E01.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := tonightAddon(t, m, []catalogSnapshotItem{{ID: "tt0000001", Type: "series", Name: "I aften"}})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.watchlist = profileWatchlist{"kids": {{IMDb: "tt0000001", Kind: "series", Title: "I aften"}}}
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	shield.pause(1)
	server := &Server{profiles: []*addon{a}, premeasureTonightClock: func() time.Time { return now }}
	result, err := server.PremeasureTonight(context.Background())
	if err != nil || result.Status != PremeasureTonightWaitingForShield || result.Queued != 0 {
		t.Fatalf("shield result = %+v err=%v", result, err)
	}
	time.Sleep(50 * time.Millisecond)
	if len(m.snapshotSearch()) != 0 || len(m.snapshotPrepares()) != 0 {
		t.Fatalf("shield active did work: searches=%v prepares=%v", m.snapshotSearch(), m.snapshotPrepares())
	}
	// The shield no-op does not spend the one-minute trigger cooldown.
	shield.resume()
	result, err = server.PremeasureTonight(context.Background())
	if err != nil || result.Status != PremeasureTonightQueued || result.Queued != 1 {
		t.Fatalf("after shield result = %+v err=%v", result, err)
	}
	waitForTonight(t, func() bool { return len(m.snapshotPrepares()) == 1 })
	waitForTonightIdle(t, a)
}

func TestPremeasureTonightRateLimitAndAlreadyReady(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Show.S01E01.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := tonightAddon(t, m, []catalogSnapshotItem{{ID: "tt0000001", Type: "series", Name: "I aften"}})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.watchlist = profileWatchlist{"kids": {{IMDb: "tt0000001", Kind: "series", Title: "I aften"}}}
	clock := now
	server := &Server{profiles: []*addon{a}, premeasureTonightClock: func() time.Time { return clock }}
	first, err := server.PremeasureTonight(context.Background())
	if err != nil || first.Status != PremeasureTonightQueued || first.Queued != 1 {
		t.Fatalf("first = %+v err=%v", first, err)
	}
	film := premeasureFilm{ID: "tt0000001", Kind: "series", Season: 1, Episode: 1, Phase: phasePersonal}
	waitForTonight(t, func() bool {
		probe := film
		probe.Phase = phaseHomeRows
		result, ok := a.usenet.premeasureShortcut(probe, clock)
		return ok && coveredOutcome(result.Outcome)
	})
	searches, prepares := len(m.snapshotSearch()), len(m.snapshotPrepares())
	if searches == 0 || prepares != 1 {
		t.Fatalf("first call searches=%d prepares=%v", searches, m.snapshotPrepares())
	}
	second, err := server.PremeasureTonight(context.Background())
	if err != nil || second.Status != PremeasureTonightRateLimited || second.Queued != 0 {
		t.Fatalf("second within a minute = %+v err=%v", second, err)
	}
	if len(m.snapshotSearch()) != searches || len(m.snapshotPrepares()) != prepares {
		t.Fatalf("rate-limited second call did duplicate work: searches=%v prepares=%v", m.snapshotSearch(), m.snapshotPrepares())
	}
	clock = clock.Add(2 * time.Minute)
	third, err := server.PremeasureTonight(context.Background())
	if err != nil || third.Status != PremeasureTonightAlreadyReady || third.Queued != 0 {
		t.Fatalf("already ready = %+v err=%v", third, err)
	}
	if len(m.snapshotSearch()) != searches || len(m.snapshotPrepares()) != prepares {
		t.Fatalf("already-ready call did work: searches=%v prepares=%v", m.snapshotSearch(), m.snapshotPrepares())
	}
	// The day after, none of the saved series is on.
	clock = clock.Add(24 * time.Hour)
	if none, err := server.PremeasureTonight(context.Background()); err != nil || none.Status != PremeasureTonightNothing || none.Queued != 0 {
		t.Fatalf("nothing on = %+v err=%v", none, err)
	}
	waitForTonightIdle(t, a)
}

func TestPremeasureTonightRefusesWhileNightlyRunIsBusy(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	m := &premeasureMM{}
	a := tonightAddon(t, m, []catalogSnapshotItem{{ID: "tt0000001", Type: "series", Name: "I aften"}})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	a.watchlist = profileWatchlist{"kids": {{IMDb: "tt0000001", Kind: "series", Title: "I aften"}}}
	a.premeasureGate.Lock()
	server := &Server{profiles: []*addon{a}, premeasureTonightClock: func() time.Time { return now }}
	if _, err := server.PremeasureTonight(context.Background()); !errors.Is(err, ErrPremeasureBusy) {
		t.Fatalf("err = %v, want ErrPremeasureBusy", err)
	}
	a.premeasureGate.Unlock()
}

func TestPremeasureTonightFindsASeriesSavedBehindManyFilms(t *testing.T) {
	a := tonightAddon(t, &premeasureMM{}, []catalogSnapshotItem{{ID: "tt0000001", Type: "series", Name: "I aften"}})
	a.episodes.shows["tt0000001"] = showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-16"}}
	var saved []WatchItem
	for i := range premeasureFavoritesLimit {
		saved = append(saved, WatchItem{IMDb: fmt.Sprintf("tt1%06d", i), Kind: "movie", Title: "Film"})
	}
	a.watchlist = profileWatchlist{"kids": append(saved, WatchItem{IMDb: "tt0000001", Kind: "series", Title: "I aften"})}
	films := a.premeasureTonightFilms(t.Context(), time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen))
	if len(films) != 1 || films[0].ID != "tt0000001" {
		t.Fatalf("films = %+v", films)
	}
}

// An American episode is shown there in the evening, which is the next morning
// here. A Danish one is on the same day.
func TestTonightFollowsTheDayTheEpisodeIsNewInDenmark(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, copenhagen)
	a := tonightAddon(t, &premeasureMM{}, []catalogSnapshotItem{
		{ID: "tt0000001", Type: "series", Name: "American", Language: "en"},
		{ID: "tt0000002", Type: "series", Name: "Dansk", Language: "da"},
	})
	for _, id := range []string{"tt0000001", "tt0000002"} {
		a.episodes.shows[id] = showSchedule{
			Last: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-15"},
			Next: &airedEpisode{Season: 1, Episode: 2, AirDate: "2026-12-16"},
		}
	}
	a.watchlist = profileWatchlist{"kids": {{IMDb: "tt0000001", Kind: "series", Title: "American"}, {IMDb: "tt0000002", Kind: "series", Title: "Dansk"}}}
	got := map[string]int{}
	for _, film := range a.premeasureTonightFilms(t.Context(), now) {
		got[film.ID] = film.Episode
	}
	if len(got) != 2 || got["tt0000001"] != 1 || got["tt0000002"] != 2 {
		t.Fatalf("episodes = %v", got)
	}
}
