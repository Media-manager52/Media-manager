package stremio

// "Nye afsnit" and "Kommende afsnit": episode rows built the way the owner's
// Plex gateway builds them. Per show, TMDB's
// /tv/{id} gives the last aired and the next announced episode; shows that
// still run are checked daily, the rest weekly, failures again after an hour.
// "Nye afsnit" lists shows with an episode aired in the last days (newest
// first), "Kommende afsnit" each show's next episode (soonest first). A Nuvio
// card shows a series, not an episode, so the air date and episode number go
// in releaseInfo, which Nuvio prints under the poster ("I morgen · S2 E5").
//
// The shows are the series of the snapshot libraries that have an episode
// row. The schedule is kept in memory and saved to the state directory, so a
// restart does not ask TMDB about every show again.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
	_ "time/tzdata" // Europe/Copenhagen in a container without zoneinfo
)

const (
	episodesNew      = "new"
	episodesUpcoming = "upcoming"
	// The combined home rows: every series library with episode rows.
	newEpisodesRowID      = "new-episodes"
	upcomingEpisodesRowID = "upcoming-episodes"

	episodeActiveWindow = 120 * 24 * time.Hour
	// TMDB often adds the next episode on the day itself (the julekalendere
	// list one day at a time), so running shows are asked every few hours.
	episodeActiveStale = 3 * time.Hour
	// A show whose "next" episode has aired is asked again after an hour,
	// so Kommende afsnit gets the episode after it.
	episodeAiredStale  = time.Hour
	episodeIdleStale   = 7 * 24 * time.Hour
	episodeFailedRetry = time.Hour
	// A pass stops after this many failures in a row (TMDB or the network
	// is down) instead of marking every show failed.
	episodeMaxFailures  = 5
	episodeRefreshEvery = 15 * time.Minute
)

// tmdbEpisodeLanguage asks TMDB for Danish episode titles and overviews.
const tmdbEpisodeLanguage = "da-DK"

type airedEpisode struct {
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Name     string `json:"name,omitempty"`
	AirDate  string `json:"air_date"`
	Overview string `json:"overview,omitempty"`
}

type showSchedule struct {
	TMDBID    int           `json:"tmdb_id,omitempty"`
	Status    string        `json:"status,omitempty"`
	Backdrop  string        `json:"backdrop,omitempty"`
	Last      *airedEpisode `json:"last,omitempty"`
	Next      *airedEpisode `json:"next,omitempty"`
	CheckedAt time.Time     `json:"checked_at"`
	Error     string        `json:"error,omitempty"`
}

type episodeSchedule struct {
	mu    sync.RWMutex
	shows map[string]showSchedule // by snapshot id (IMDb or tmdb:N)
	path  string
	pace  time.Duration
	now   func() time.Time
}

func newEpisodeSchedule(stateDir string) *episodeSchedule {
	s := &episodeSchedule{shows: map[string]showSchedule{}, pace: 300 * time.Millisecond, now: time.Now}
	if stateDir == "" {
		return s
	}
	s.path = filepath.Join(stateDir, "episode-schedule.json")
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("episodes: %v", err)
		}
		return s
	}
	if err := json.Unmarshal(raw, &s.shows); err != nil {
		logf("episodes: ignoring %s: %v", s.path, err)
		s.shows = map[string]showSchedule{}
	}
	return s
}

func (s *episodeSchedule) save() {
	if s.path == "" {
		return
	}
	s.mu.RLock()
	raw, err := json.Marshal(s.shows)
	s.mu.RUnlock()
	if err == nil {
		// A new installation has no state folder before something is saved.
		err = os.MkdirAll(filepath.Dir(s.path), 0o700)
	}
	if err == nil {
		tmp := s.path + ".tmp"
		if err = os.WriteFile(tmp, raw, 0o600); err == nil {
			err = os.Rename(tmp, s.path)
		}
	}
	if err != nil {
		logf("episodes: save: %v", err)
	}
}

func (s *episodeSchedule) get(id string) (showSchedule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	show, ok := s.shows[id]
	return show, ok
}
