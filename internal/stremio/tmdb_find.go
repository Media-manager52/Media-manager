package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

func (r *tmdbResolver) Meta(ctx context.Context, kind, imdb string) (cinemetaMeta, error) {
	if r == nil {
		return cinemetaMeta{}, fmt.Errorf("TMDB is not configured")
	}
	key := kind + ":" + imdb
	r.mu.Lock()
	cached, ok := r.cache[key]
	r.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.meta, nil
	}

	endpoint := r.base + "/find/" + url.PathEscape(imdb) + "?external_source=imdb_id"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return cinemetaMeta{}, err
	}
	response, err := r.do(request)
	if err != nil {
		return cinemetaMeta{}, fmt.Errorf("TMDB is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return cinemetaMeta{}, fmt.Errorf("TMDB returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		Movies []struct {
			Title            string `json:"title"`
			OriginalTitle    string `json:"original_title"`
			OriginalLanguage string `json:"original_language"`
			ReleaseDate      string `json:"release_date"`
		} `json:"movie_results"`
		Shows []struct {
			Name             string `json:"name"`
			OriginalName     string `json:"original_name"`
			OriginalLanguage string `json:"original_language"`
			FirstAirDate     string `json:"first_air_date"`
		} `json:"tv_results"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&payload); err != nil {
		return cinemetaMeta{}, fmt.Errorf("TMDB returned invalid JSON: %w", err)
	}
	meta := cinemetaMeta{}
	if kind == "series" {
		if len(payload.Shows) > 0 {
			show := payload.Shows[0]
			meta.Name = searchName(show.Name, show.OriginalName, show.OriginalLanguage)
			meta.original = meta.Name != show.Name
			meta.englishName, meta.originalLanguage = show.Name, show.OriginalLanguage
			meta.Year = yearPrefix(payload.Shows[0].FirstAirDate)
		}
	} else if len(payload.Movies) > 0 {
		movie := payload.Movies[0]
		meta.Name = searchName(movie.Title, movie.OriginalTitle, movie.OriginalLanguage)
		meta.original = meta.Name != movie.Title
		meta.englishName, meta.originalLanguage = movie.Title, movie.OriginalLanguage
		meta.Year = yearPrefix(payload.Movies[0].ReleaseDate)
	}
	if meta.Name == "" || meta.FirstYear() == 0 {
		return cinemetaMeta{}, fmt.Errorf("TMDB has no usable entry for %s", imdb)
	}
	r.mu.Lock()
	if len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	r.cache[key] = tmdbCacheEntry{meta: meta, until: time.Now().Add(24 * time.Hour)}
	r.mu.Unlock()
	return meta, nil
}
