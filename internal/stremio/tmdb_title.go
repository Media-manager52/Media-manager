package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// tmdbIDPrefix is the ID scheme Nuvio (and other Stremio clients) use for
// titles opened from TMDB-backed catalogs, search, Trakt or Simkl. A client
// refuses to ask an addon for streams when no installed addon declares the
// title's ID prefix, which Nuvio reports as "Playback isn't available for
// this title with your current setup".
const tmdbIDPrefix = "tmdb:"

var tmdbKeyPattern = regexp.MustCompile(`^tmdb:[1-9][0-9]{0,9}$`)

// streamID rewrites a TMDB stream ID ("tmdb:603" or "tmdb:1399:1:2") to the
// equivalent IMDb ID ("tt0133093" or "tt0944947:1:2"). A title TMDB knows
// but has no IMDb link for keeps its normalised TMDB ID, which Media Manager
// can search by. Other IDs pass through unchanged.
func (r *tmdbResolver) streamID(ctx context.Context, kind, id string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(id), tmdbIDPrefix) {
		return id, nil
	}
	parts := strings.Split(id[len(tmdbIDPrefix):], ":")
	tmdbID, err := strconv.Atoi(parts[0])
	if err != nil || tmdbID <= 0 || (len(parts) != 1 && len(parts) != 3) {
		return "", fmt.Errorf("invalid TMDB id %q", id)
	}
	title, err := r.tmdbTitle(ctx, kind, tmdbID)
	if err != nil {
		return "", err
	}
	parts[0] = title.imdb
	if parts[0] == "" {
		parts[0] = tmdbIDPrefix + strconv.Itoa(tmdbID)
	}
	return strings.Join(parts, ":"), nil
}

// TMDBMeta returns the title and year for a TMDB ID that has no IMDb link.
func (r *tmdbResolver) TMDBMeta(ctx context.Context, kind string, tmdbID int) (cinemetaMeta, error) {
	title, err := r.tmdbTitle(ctx, kind, tmdbID)
	if err != nil {
		return cinemetaMeta{}, err
	}
	if title.meta.Name != "" && title.meta.FirstYear() == 0 {
		// The title page may be cached from before a search showed a date.
		section := "movie"
		if kind == "series" {
			section = "tv"
		}
		title.meta.Year = yearPrefix(r.searchDate(section, tmdbID))
	}
	if title.meta.Name == "" || title.meta.FirstYear() == 0 {
		return cinemetaMeta{}, fmt.Errorf("TMDB has no usable title for %d", tmdbID)
	}
	return title.meta, nil
}

func (r *tmdbResolver) tmdbTitle(ctx context.Context, kind string, tmdbID int) (tmdbCacheEntry, error) {
	if r == nil {
		return tmdbCacheEntry{}, fmt.Errorf("TMDB is not configured")
	}
	section := "movie"
	if kind == "series" {
		section = "tv"
	}
	key := "title:" + section + ":" + strconv.Itoa(tmdbID)
	r.mu.Lock()
	cached, ok := r.cache[key]
	r.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		if cached.meta.Name == "" {
			return tmdbCacheEntry{}, fmt.Errorf("TMDB has no %s %d", section, tmdbID)
		}
		return cached, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/"+section+"/"+strconv.Itoa(tmdbID)+"?append_to_response=external_ids,release_dates", nil)
	if err != nil {
		return tmdbCacheEntry{}, err
	}
	response, err := r.do(request)
	if err != nil {
		return tmdbCacheEntry{}, fmt.Errorf("TMDB is unreachable: %w", err)
	}
	defer response.Body.Close()
	var payload struct {
		Title            string `json:"title"`
		OriginalTitle    string `json:"original_title"`
		Name             string `json:"name"`
		OriginalName     string `json:"original_name"`
		OriginalLanguage string `json:"original_language"`
		ReleaseDate      string `json:"release_date"`
		FirstAirDate     string `json:"first_air_date"`
		IMDb             string `json:"imdb_id"`
		External         struct {
			IMDb string `json:"imdb_id"`
		} `json:"external_ids"`
		tmdbDateFallbacks
	}
	switch response.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(&payload); err != nil {
			return tmdbCacheEntry{}, fmt.Errorf("TMDB returned invalid JSON: %w", err)
		}
	case http.StatusNotFound:
		// Remember a missing title briefly, like a missing IMDb link below.
	default:
		return tmdbCacheEntry{}, fmt.Errorf("TMDB returned HTTP %d", response.StatusCode)
	}
	entry := tmdbCacheEntry{}
	if section == "tv" {
		name := searchName(payload.Name, payload.OriginalName, payload.OriginalLanguage)
		entry.meta = cinemetaMeta{Name: name, Year: yearPrefix(r.titleDate(section, tmdbID, payload.FirstAirDate, payload.tmdbDateFallbacks)), original: name != payload.Name, englishName: payload.Name, originalLanguage: payload.OriginalLanguage}
	} else {
		name := searchName(payload.Title, payload.OriginalTitle, payload.OriginalLanguage)
		entry.meta = cinemetaMeta{Name: name, Year: yearPrefix(r.titleDate(section, tmdbID, payload.ReleaseDate, payload.tmdbDateFallbacks)), original: name != payload.Title, englishName: payload.Title, originalLanguage: payload.OriginalLanguage}
	}
	for _, imdb := range []string{payload.External.IMDb, payload.IMDb} {
		if imdb = strings.TrimSpace(imdb); imdbPattern.MatchString(imdb) {
			entry.imdb = imdb
			break
		}
	}
	// TMDB links rarely change; a missing link is retried sooner because
	// TMDB editors often add the IMDb id to new titles within days.
	ttl := 7 * 24 * time.Hour
	if entry.imdb == "" {
		ttl = 6 * time.Hour
	}
	entry.until = time.Now().Add(ttl)
	r.mu.Lock()
	if len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	r.cache[key] = entry
	r.mu.Unlock()
	if entry.meta.Name == "" {
		return tmdbCacheEntry{}, fmt.Errorf("TMDB has no %s %d", section, tmdbID)
	}
	return entry, nil
}
