package stremio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type orderedWatchlist []WatchItem

func (w *orderedWatchlist) Add(context.Context, string, WatchItem) error { return nil }
func (w *orderedWatchlist) Remove(context.Context, string, string) error { return nil }
func (w *orderedWatchlist) List(context.Context, string) ([]WatchItem, error) {
	return nil, nil
}
func (w *orderedWatchlist) ProfileTitles(context.Context, string, int) ([]WatchItem, error) {
	return []WatchItem(*w), nil
}

func TestPremeasurePersonalTitlesComeBeforeGenericRows(t *testing.T) {
	now := time.Now()
	items := []catalogSnapshotItem{
		{ID: "tt0000101", Type: "movie", Name: "Saved Film"},
		{ID: "tt0000201", Type: "series", Name: "Saved Show"},
		{ID: "tt0000202", Type: "series", Name: "Watched Show"},
		{ID: "tt0000203", Type: "series", Name: "Old Show"},
		{ID: "tt0000204", Type: "series", Name: "Kids Show"},
		{ID: "tt0000205", Type: "series", Name: "Furthest Show"},
		{ID: "tt0000301", Type: "movie", Name: "Generic Film"},
	}
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"home": items}, byID: map[string]catalogSnapshotItem{}}
	for _, item := range items {
		snapshot.byID[item.ID] = item
	}
	a := &addon{cfg: config{PremeasureRows: []string{"home"}, PremeasureDepth: 20}}
	a.snapshot.Store(snapshot)
	watchlist := orderedWatchlist{{IMDb: "tt0000101", Kind: "movie", Title: "Saved Film"}, {IMDb: "tt0000201", Kind: "series", Title: "Saved Show"}}
	a.watchlist = &watchlist
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{Kind: "series", Title: "Saved Show", IMDb: "tt0000201", Profile: "main", Season: 2, Episode: 2, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour)},
		{Kind: "series", Title: "Watched Show", IMDb: "tt0000202", Profile: "main", Season: 1, Episode: 4, StartedAt: now.Add(-3 * time.Hour), LastActivity: now.Add(-2 * time.Hour)},
		{Kind: "series", Title: "Old Show", IMDb: "tt0000203", Profile: "main", Season: 1, Episode: 2, StartedAt: now.Add(-20 * 24 * time.Hour), LastActivity: now.Add(-16 * 24 * time.Hour)},
		{Kind: "series", Title: "Kids Show", IMDb: "tt0000204", Profile: "kids", Season: 1, Episode: 2, StartedAt: now.Add(-time.Hour), LastActivity: now.Add(-30 * time.Minute)},
		{Kind: "series", Title: "Furthest Show", IMDb: "tt0000205", Profile: "main", Season: 2, Episode: 3, StartedAt: now.Add(-5 * time.Hour), LastActivity: now.Add(-4 * time.Hour)},
		{Kind: "series", Title: "Furthest Show", IMDb: "tt0000205", Profile: "main", Season: 1, Episode: 8, StartedAt: now.Add(-3 * time.Hour), LastActivity: now.Add(-2 * time.Hour)},
	}
	a.playback = tracker

	films := a.premeasureFilms()
	if len(films) < 7 {
		t.Fatalf("films = %+v", films)
	}
	personal := films[:4]
	for i, film := range personal {
		if film.Phase != phasePersonal || !film.Personal {
			t.Fatalf("film %d is not personal: %+v", i, film)
		}
	}
	if personal[0].ID != "tt0000101" || personal[1].ID != "tt0000201" {
		t.Fatalf("saved titles are not first: %+v", personal)
	}
	if personal[1].Season != 2 || personal[1].Episode != 3 {
		t.Fatalf("saved series should use its next episode, got %+v", personal[1])
	}
	byID := map[string]premeasureFilm{}
	for _, film := range films {
		byID[film.ID] = film
	}
	if byID["tt0000202"].Season != 1 || byID["tt0000202"].Episode != 5 || byID["tt0000202"].Phase != phasePersonal {
		t.Fatalf("watched series = %+v", byID["tt0000202"])
	}
	if byID["tt0000205"].Season != 2 || byID["tt0000205"].Episode != 4 || byID["tt0000205"].Phase != phasePersonal {
		t.Fatalf("furthest episode did not win: %+v", byID["tt0000205"])
	}
	if byID["tt0000203"].Phase == phasePersonal || byID["tt0000204"].Phase == phasePersonal {
		t.Fatalf("old or other-profile series became personal: %+v %+v", byID["tt0000203"], byID["tt0000204"])
	}
	genericAt := -1
	for i, film := range films {
		if film.ID == "tt0000301" {
			genericAt = i
		}
	}
	if genericAt <= len(personal)-1 {
		t.Fatalf("generic title at %d, personal titles = %+v", genericAt, personal)
	}

	// Personal coverage is separate, while a personal title that is also on a
	// home row still counts as part of that row's first screen.
	report := premeasureReport{Films: make([]premeasureResult, len(films))}
	for i, film := range films {
		report.Films[i] = premeasureResult{IMDb: film.ID, Places: film.Places, Phase: film.Phase, Season: film.Season, Episode: film.Episode, Outcome: premeasureMissing}
	}
	report.Films[0].Outcome = premeasureLibrary
	a.usenet = &usenetService{a: a}
	a.usenet.summarizePremeasure(&report, films)
	if report.Personal != (premeasureCount{Films: 4, Covered: 1}) || report.FirstScreen.Films != 7 {
		t.Fatalf("personal = %+v, first screen = %+v", report.Personal, report.FirstScreen)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "report.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if summary := readPremeasureSummary(path); summary == nil || summary.Personal != report.Personal {
		t.Fatalf("readiness personal = %+v", summary)
	}
}

func TestPremeasureEpisodeHistoryDoesNotReuseFirstEpisodeResult(t *testing.T) {
	now := time.Now()
	a := &addon{cfg: config{}}
	u := &usenetService{a: a}
	u.premeasured.checked = map[string]premeasureCheck{
		"tt0000202": {At: now, Outcome: premeasureMissing, Reason: "first episode checked"},
	}
	film := premeasureFilm{ID: "tt0000202", Kind: "series", Season: 1, Episode: 5, Phase: phaseCatalog}
	if _, ok := u.premeasureShortcut(film, now); ok {
		t.Fatal("season-one first-episode result hid the next episode")
	}
	u.premeasured.checked[premeasureCheckKey(film.target())] = premeasureCheck{At: now, Outcome: premeasureMissing}
	if result, ok := u.premeasureShortcut(film, now); !ok || result.Season != 1 || result.Episode != 5 {
		t.Fatalf("episode shortcut = %+v, %v", result, ok)
	}
}

func TestPremeasureMainSavedTitleOutsideCatalogIsStillPrepared(t *testing.T) {
	item := catalogSnapshotItem{ID: "tt0000001", Type: "movie", Name: "Catalog Film"}
	a := &addon{cfg: config{PremeasureRows: []string{"home"}, PremeasureDepth: 1}}
	a.snapshot.Store(&catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"home": {item}}, byID: map[string]catalogSnapshotItem{item.ID: item}})
	watchlist := orderedWatchlist{{IMDb: "tt9999999", Kind: "movie", Title: "Saved Outside Catalog"}}
	a.watchlist = &watchlist
	films := a.premeasureFilms()
	if len(films) != 2 || films[0].ID != "tt9999999" || films[0].Phase != phasePersonal || films[1].ID != "tt0000001" {
		t.Fatalf("films = %+v", films)
	}
}

func TestPremeasureContinueWatchingUsesCachedEpisodesAcrossSeasons(t *testing.T) {
	now := time.Now()
	items := []catalogSnapshotItem{
		{ID: "tt0000401", Type: "series", Name: "Season Boundary"},
		{ID: "tt0000402", Type: "series", Name: "Caught Up"},
		{ID: "tt0000403", Type: "series", Name: "No Cached Page"},
	}
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"home": items}, byID: map[string]catalogSnapshotItem{}}
	for _, item := range items {
		snapshot.byID[item.ID] = item
	}
	a := &addon{cfg: config{PremeasureRows: []string{"home"}, PremeasureDepth: 10}}
	a.snapshot.Store(snapshot)
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{Kind: "series", Title: "Season Boundary", IMDb: "tt0000401", Profile: "main", Season: 1, Episode: 8, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour)},
		{Kind: "series", Title: "Caught Up", IMDb: "tt0000402", Profile: "main", Season: 1, Episode: 2, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour)},
		{Kind: "series", Title: "No Cached Page", IMDb: "tt0000403", Profile: "main", Season: 1, Episode: 3, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour)},
	}
	a.playback = tracker
	a.metaCache.put("series:tt0000401", []byte(`{"meta":{"videos":[{"season":1,"episode":8,"released":"2020-01-01T00:00:00Z"},{"season":2,"episode":1,"released":"2020-02-01T00:00:00Z"}]}}`), time.Hour)
	a.metaCache.put("series:tt0000402", []byte(`{"meta":{"videos":[{"season":1,"episode":1,"released":"2020-01-01T00:00:00Z"},{"season":1,"episode":2,"released":"2020-01-08T00:00:00Z"}]}}`), time.Hour)

	continuations := a.premeasureContinueWatching(snapshot)
	byID := map[string]premeasureContinuation{}
	for _, next := range continuations {
		byID[next.Item.ID] = next
	}
	if got := byID["tt0000401"]; got.Season != 2 || got.Episode != 1 {
		t.Fatalf("season boundary = %+v, want S2E1", got)
	}
	if _, ok := byID["tt0000402"]; ok {
		t.Fatalf("caught-up series got a continuation: %+v", byID["tt0000402"])
	}
	if got := byID["tt0000403"]; got.Season != 1 || got.Episode != 4 {
		t.Fatalf("uncached next episode = %+v, want S1E4", got)
	}
}

func TestPremeasureLoadsTheEpisodeListAfterASeasonFinale(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"meta":{"name":"Show","videos":[{"season":1,"episode":8,"released":"2020-01-01T00:00:00Z"},{"season":2,"episode":1,"released":"2020-02-01T00:00:00Z"}]}}`)
	}))
	defer provider.Close()
	a := newAddon(config{PremeasureRows: []string{"home"}, PremeasureDepth: 10}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	item := catalogSnapshotItem{ID: "tt0000401", Type: "series", Name: "Show"}
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{"home": {item}}, byID: map[string]catalogSnapshotItem{item.ID: item}}
	a.snapshot.Store(snapshot)
	now := time.Now()
	a.playback = newPlaybackTracker("")
	a.playback.history = []PlaybackSession{{Kind: "series", Title: "Show", IMDb: item.ID, Profile: "main", Season: 1, Episode: 8, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour)}}
	a.loadContinuePages(t.Context())
	next := a.premeasureContinueWatching(a.currentSnapshot())
	if len(next) != 1 || next[0].Season != 2 || next[0].Episode != 1 {
		t.Fatalf("next = %+v, want S2E1", next)
	}
}
