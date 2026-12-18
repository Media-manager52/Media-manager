package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// tmdbImageBase serves TMDB artwork; w1280 is sharp on a TV tile.
const tmdbImageBase = "https://image.tmdb.org/t/p/w1280"

// Backdrop returns the TMDB backdrop image URL for an IMDb id.
func (r *tmdbResolver) Backdrop(ctx context.Context, kind, imdb string) (string, error) {
	if r == nil {
		return "", fmt.Errorf("TMDB is not configured")
	}
	key := "backdrop:" + kind + ":" + imdb
	r.mu.Lock()
	cached, ok := r.cache[key]
	r.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		return cached.meta.Poster, nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/find/"+url.PathEscape(imdb)+"?external_source=imdb_id", nil)
	if err != nil {
		return "", err
	}
	response, err := r.do(request)
	if err != nil {
		return "", fmt.Errorf("TMDB is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TMDB returned HTTP %d", response.StatusCode)
	}
	var payload struct {
		Movies []struct {
			Backdrop string `json:"backdrop_path"`
		} `json:"movie_results"`
		Shows []struct {
			Backdrop string `json:"backdrop_path"`
		} `json:"tv_results"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&payload); err != nil {
		return "", fmt.Errorf("TMDB returned invalid JSON: %w", err)
	}
	path := ""
	if kind == "series" && len(payload.Shows) > 0 {
		path = payload.Shows[0].Backdrop
	} else if kind != "series" && len(payload.Movies) > 0 {
		path = payload.Movies[0].Backdrop
	}
	backdrop := ""
	if strings.HasPrefix(path, "/") {
		backdrop = tmdbImageBase + path
	}
	r.mu.Lock()
	if len(r.cache) >= 10000 {
		r.cache = map[string]tmdbCacheEntry{}
	}
	// The cache entry reuses meta.Poster for the backdrop URL.
	r.cache[key] = tmdbCacheEntry{meta: cinemetaMeta{Poster: backdrop}, until: time.Now().Add(7 * 24 * time.Hour)}
	r.mu.Unlock()
	return backdrop, nil
}
