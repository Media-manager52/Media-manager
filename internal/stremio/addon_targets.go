package stremio

import (
	"fmt"
	"strconv"
	"strings"
)

func (t target) variant() string {
	if t.Kind == "series" {
		return fmt.Sprintf("season:%02d:episode:%02d", t.Season, t.Episode)
	}
	return ""
}

func (t target) stremioID() string {
	if t.Kind == "series" {
		return fmt.Sprintf("%s:%d:%d", t.IMDb, t.Season, t.Episode)
	}
	return t.IMDb
}

// tmdbID returns the TMDB id of a title that has no IMDb link.
func (t target) tmdbID() (int, bool) {
	if !tmdbKeyPattern.MatchString(t.IMDb) {
		return 0, false
	}
	id, err := strconv.Atoi(strings.TrimPrefix(t.IMDb, tmdbIDPrefix))
	return id, err == nil
}

// parseStreamTarget also accepts the "tmdb:N" form streamID leaves for titles
// without an IMDb link. Request pages keep using parseTarget (IMDb only).
func parseStreamTarget(kind, id string) (target, bool) {
	id = strings.TrimSuffix(id, ".json")
	if ufcIDPattern.MatchString(id) || boxingIDPattern.MatchString(id) || wrestlingIDPattern.MatchString(id) {
		return target{Kind: "movie", IMDb: id}, kind == "movie"
	}
	if !strings.HasPrefix(id, tmdbIDPrefix) {
		return parseTarget(kind, id)
	}
	parts := strings.Split(id, ":")
	key := strings.Join(parts[:min(2, len(parts))], ":")
	if !tmdbKeyPattern.MatchString(key) {
		return target{}, false
	}
	// Reuse the IMDb parser for the season/episode rules with a stand-in id.
	t, ok := parseTarget(kind, strings.Join(append([]string{"tt1"}, parts[2:]...), ":"))
	t.IMDb = key
	return t, ok
}

func parseTarget(kind, id string) (target, bool) {
	id = strings.TrimSuffix(id, ".json")
	switch kind {
	case "movie":
		return target{Kind: kind, IMDb: id}, imdbPattern.MatchString(id)
	case "series":
		parts := strings.Split(id, ":")
		if len(parts) != 3 || !imdbPattern.MatchString(parts[0]) {
			return target{}, false
		}
		season, seasonErr := strconv.Atoi(parts[1])
		episode, episodeErr := strconv.Atoi(parts[2])
		if seasonErr != nil || episodeErr != nil || season < 0 || season > 999 || episode < 1 || episode > 9999 {
			return target{}, false
		}
		return target{Kind: kind, IMDb: parts[0], Season: season, Episode: episode}, true
	}
	return target{}, false
}
