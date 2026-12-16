package stremio

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TMDB search rows. Nuvio's own search asks every addon catalog that accepts
// "search"; Cinemeta only knows IMDb titles, so new Danish TV (TV 2, DR) that
// only TMDB lists never showed up. These rows search TMDB directly and return
// tmdb: ids, which this addon already serves meta and streams for.
const (
	tmdbSearchMovieID  = "tmdb-search-movie"
	tmdbSearchSeriesID = "tmdb-search-series"
	tmdbSearchName     = "Alle titler (TMDB)"
	tmdbSearchTTL      = 15 * time.Minute
	tmdbSearchMaxQuery = 120
)

func (a *addon) tmdbSearchManifestRows() []map[string]any {
	if a.tmdb == nil || a.cfg.KidsMode {
		// Kids only see their curated rows; TMDB search is unfiltered.
		return nil
	}
	extra := []map[string]any{{"name": "search", "isRequired": true}}
	return []map[string]any{
		{"type": "movie", "id": tmdbSearchMovieID, "name": tmdbSearchName, "extra": extra},
		{"type": "series", "id": tmdbSearchSeriesID, "name": tmdbSearchName, "extra": extra},
	}
}

// tmdbSearchCatalog reports whether catalogID is a TMDB search row and, if so,
// answers it.
func (a *addon) tmdbSearchCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != tmdbSearchMovieID && catalogID != tmdbSearchSeriesID {
		return false
	}
	if a.tmdb == nil || a.cfg.KidsMode || (catalogID == tmdbSearchMovieID) != (kind == "movie") || (catalogID == tmdbSearchSeriesID) != (kind == "series") {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	query := strings.TrimSpace(extra.Get("search"))
	if query == "" || len(query) > tmdbSearchMaxQuery {
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
		return true
	}
	ctx, cancel := withBudget(r.Context(), catalogResponseBudget)
	defer cancel()
	metas, err := a.tmdb.Search(ctx, kind, query)
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("TMDb")
		}
		logf("TMDB search %s %q: %v", kind, query, err)
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": []any{}})
		return true
	}
	writeJSON(w, http.StatusOK, int(tmdbSearchTTL.Seconds()), map[string]any{"metas": metas})
	return true
}

type tmdbSearchEntry struct {
	metas []map[string]any
	until time.Time
}

// Search returns TMDB matches of one kind as Stremio meta previews with tmdb:
// ids. Danish titles and overviews are preferred. It uses TMDB's multi search
// for both kinds: on 2026-11-25 /search/movie missed "Da Susan blev
// Narkosmugler" while /search/multi found it, and one call serves both rows.
func (r *tmdbResolver) Search(ctx context.Context, kind, query string) ([]map[string]any, error) {
	if r == nil {
		return nil, errors.New("TMDB is not configured")
	}
	key := strings.ToLower(query)
	r.mu.Lock()
	cached, ok := r.searches[key]
	r.mu.Unlock()
	if !ok || !time.Now().Before(cached.until) {
		fresh, err := r.searchMulti(ctx, query)
		if err != nil {
			if !ok {
				return nil, err
			}
			// Keep the stale answer rather than lose the whole row.
		} else {
			cached = fresh
			r.mu.Lock()
			if r.searches == nil || len(r.searches) >= 2000 {
				r.searches = map[string]tmdbSearchEntry{}
			}
			r.searches[key] = cached
			r.mu.Unlock()
		}
	}
	metas := make([]map[string]any, 0, len(cached.metas))
	for _, meta := range cached.metas {
		if meta["type"] == kind {
			metas = append(metas, meta)
		}
	}
	return metas, nil
}

func (r *tmdbResolver) searchMulti(ctx context.Context, query string) (tmdbSearchEntry, error) {
	var page struct {
		Results []struct {
			ID           int     `json:"id"`
			MediaType    string  `json:"media_type"`
			Title        string  `json:"title"`
			Name         string  `json:"name"`
			Overview     string  `json:"overview"`
			Poster       string  `json:"poster_path"`
			Backdrop     string  `json:"backdrop_path"`
			ReleaseDate  string  `json:"release_date"`
			FirstAirDate string  `json:"first_air_date"`
			Popularity   float64 `json:"popularity"`
		} `json:"results"`
	}
	params := url.Values{"query": {query}, "language": {"da-DK"}, "include_adult": {"false"}, "page": {"1"}}
	if err := r.getJSON(ctx, "/search/multi?"+params.Encode(), &page); err != nil {
		return tmdbSearchEntry{}, err
	}
	metas := make([]map[string]any, 0, len(page.Results))
	for _, result := range page.Results {
		var kind, name, date string
		switch result.MediaType {
		case "movie":
			kind, name, date = "movie", result.Title, result.ReleaseDate
		case "tv":
			kind, name, date = "series", result.Name, result.FirstAirDate
		default:
			continue // people
		}
		if result.ID <= 0 || strings.TrimSpace(name) == "" {
			continue
		}
		// TMDB's search index sometimes has a date the title page lacks;
		// remember it so playback can still search by title and year.
		r.rememberSearchDate(result.MediaType, result.ID, date)
		meta := map[string]any{
			"id":          tmdbIDPrefix + strconv.Itoa(result.ID),
			"type":        kind,
			"name":        name,
			"description": result.Overview,
			"moviedb_id":  result.ID,
		}
		if year := yearPrefix(date); year != "" {
			meta["releaseInfo"] = year
		}
		if strings.HasPrefix(result.Poster, "/") {
			meta["poster"] = "https://image.tmdb.org/t/p/w500" + result.Poster
		}
		if strings.HasPrefix(result.Backdrop, "/") {
			meta["background"] = tmdbImageBase + result.Backdrop
		}
		metas = append(metas, meta)
	}
	return tmdbSearchEntry{metas: metas, until: time.Now().Add(tmdbSearchTTL)}, nil
}

func (r *tmdbResolver) rememberSearchDate(section string, id int, date string) {
	if yearPrefix(date) == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.searchDates == nil || len(r.searchDates) >= 10000 {
		r.searchDates = map[string]string{}
	}
	r.searchDates[section+":"+strconv.Itoa(id)] = date
}

func (r *tmdbResolver) searchDate(section string, id int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.searchDates[section+":"+strconv.Itoa(id)]
}
