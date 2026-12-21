package stremio

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// What pre-measuring keeps in the kids state folder (premeasure/): the
// covered films with their prepared file, each night's report, and a line per
// kids movie list a viewer opened.

// premeasuredFilm is a covered film's prepared upload.
type premeasuredFilm struct {
	VerifiedSpeech bool       `json:"verified_speech,omitempty"`
	Pack           *savedPack `json:"pack,omitempty"`
	Release        string     `json:"release"`
	Path           string     `json:"path"`
	CoveredAt      time.Time  `json:"covered_at"`
	// Season and Episode identify a prepared episode of a series. Missing
	// values in an older file mean its first episode.
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
}

func effectiveEpisode(season, episode int) (int, int) {
	if season < 1 {
		season = 1
	}
	if episode < 1 {
		episode = 1
	}
	return season, episode
}

func (film premeasuredFilm) matchesTarget(t target) bool {
	if t.Kind != "series" {
		return true
	}
	if film.Pack != nil {
		// A saved pack covers its whole season, or every season when it is
		// a complete-series pack.
		return film.Pack.CompleteSeries || film.Pack.Season == t.Season
	}
	season, episode := effectiveEpisode(film.Season, film.Episode)
	wantSeason, wantEpisode := effectiveEpisode(t.Season, t.Episode)
	return season == wantSeason && episode == wantEpisode
}

// premeasureCheckKey keeps the historical IMDb key for a series' first
// episode and gives every other episode its own history key.
func premeasureCheckKey(t target) string {
	if t.Kind == "series" {
		season, episode := effectiveEpisode(t.Season, t.Episode)
		if season != 1 || episode != 1 {
			return fmt.Sprintf("%s:%d:%d", t.IMDb, season, episode)
		}
	}
	return t.IMDb
}

func premeasureResultKey(result premeasureResult) string {
	return premeasureCheckKey(target{Kind: "series", IMDb: result.IMDb, Season: result.Season, Episode: result.Episode})
}

func premeasureResultFor(film premeasureFilm) premeasureResult {
	t := film.target()
	result := premeasureResult{IMDb: film.ID, Name: film.Name, Kind: t.Kind, Places: film.Places, Phase: film.Phase}
	if t.Kind == "series" {
		result.Season, result.Episode = t.Season, t.Episode
	}
	return result
}

type premeasureStore struct {
	night     nightBudget
	mu        sync.Mutex
	version   uint64
	films     map[string]premeasuredFilm
	checked   map[string]premeasureCheck
	failures  map[string]nightFailure
	measure   *premeasureMeasureSet
	firstSeen map[string]bool
	writeMu   sync.Mutex
}

func (u *usenetService) premeasurePath(name string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, premeasureDir, name)
}

// loadPremeasured marks the covered films' files ready again after a restart,
// as long as they are still on the mount. A film whose file is missing stays
// listed (the mount may not be up yet); the next night covers it again.
func (u *usenetService) loadPremeasured() {
	films := map[string]premeasuredFilm{}
	if raw, err := os.ReadFile(u.premeasurePath("covered.json")); err == nil {
		if json.Unmarshal(raw, &films) != nil {
			logf("premeasure: could not read the covered films")
		}
	}
	restored := 0
	for imdb, film := range films {
		if film.Release == "" {
			delete(films, imdb)
			continue
		}
		if !u.validPrepared(film.Path) {
			if time.Since(film.CoveredAt) > premeasureForget {
				delete(films, imdb)
			}
			continue
		}
		// A preparation made since the restart wins over the saved one.
		if !u.isPrepared(film.Release) {
			u.rememberPrepared(film.Path, film.Release)
			restored++
		}
	}
	checked := map[string]premeasureCheck{}
	if raw, err := os.ReadFile(u.premeasurePath("checked.json")); err == nil && json.Unmarshal(raw, &checked) != nil {
		logf("premeasure: could not read the checked films")
	}
	var measure *premeasureMeasureSet
	if raw, err := os.ReadFile(u.premeasurePath("measure-set.json")); err == nil {
		measure = &premeasureMeasureSet{}
		if json.Unmarshal(raw, measure) != nil {
			measure = nil
		}
	}
	failures := u.loadNightFailures()
	u.premeasured.mu.Lock()
	for key, failure := range u.premeasured.failures {
		failures[key] = failure
	}
	u.premeasured.failures = failures
	for imdb, film := range u.premeasured.films {
		films[imdb] = film
	}
	u.premeasured.films = films
	u.premeasured.version++
	for imdb, check := range u.premeasured.checked {
		checked[imdb] = check
	}
	u.premeasured.checked = checked
	if u.premeasured.measure == nil {
		u.premeasured.measure = measure
	}
	u.premeasured.mu.Unlock()
	if restored > 0 {
		// Lists built before the files were restored showed them not ready.
		u.a.invalidateStreams()
	}
}
