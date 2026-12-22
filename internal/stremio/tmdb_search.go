package stremio

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	imdbQueryPattern    = regexp.MustCompile(`(?i)^(?:https?:/{1,2})?(?:(?:www|m)\.)?imdb\.com/title/(tt\d{5,10})(?:[/?#].*)?$|^(tt\d{5,10})$`)
	trailingYearPattern = regexp.MustCompile(`^\s*(.+?)\s+\(?((?:18[89]\d|19\d\d|20\d\d))\)?\s*$`)
)

// extractIMDbQuery returns a normalized IMDb ID when query is a bare tt-id or
// an IMDb title URL, and "" otherwise.
func extractIMDbQuery(query string) string {
	match := imdbQueryPattern.FindStringSubmatch(strings.TrimSpace(query))
	if match == nil {
		return ""
	}
	if match[1] != "" {
		return strings.ToLower(match[1])
	}
	return strings.ToLower(match[2])
}

// splitQueryYear splits a trailing 4-digit release year from a search query
// ("Chat 2026" or "Chat (2026)" -> "Chat", "2026", true). A bare year ("2001")
// or a year at the start stays a plain title search.
func splitQueryYear(query string) (title, year string, ok bool) {
	match := trailingYearPattern.FindStringSubmatch(query)
	if match == nil {
		return "", "", false
	}
	title = strings.TrimSpace(match[1])
	if title == "" {
		return "", "", false
	}
	return title, match[2], true
}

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
	if imdb := extractIMDbQuery(query); imdb != "" && (err != nil || len(metas) == 0) {
		if fallback := a.cinemetaSearchPreview(ctx, kind, imdb); len(fallback) > 0 {
			writeJSON(w, http.StatusOK, int(tmdbSearchTTL.Seconds()), map[string]any{"metas": fallback})
			return true
		}
	}
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("TMDb")
		}
		a.catalogRowFailure(w, r, catalogID, err)
		return true
	}
	writeJSON(w, http.StatusOK, int(tmdbSearchTTL.Seconds()), map[string]any{"metas": metas})
	return true
}

func (a *addon) cinemetaSearchPreview(ctx context.Context, kind, imdb string) []map[string]any {
	if a.cinemeta.base == "" || a.cinemeta.client == nil {
		return nil
	}
	raw, err := a.cinemeta.RawMeta(ctx, kind, imdb)
	if err != nil {
		return nil
	}
	name, _ := raw["name"].(string)
	if strings.TrimSpace(name) == "" {
		return nil
	}
	poster, _ := raw["poster"].(string)
	if strings.TrimSpace(poster) == "" {
		poster = "https://images.metahub.space/poster/medium/" + imdb + "/img"
	}
	meta := map[string]any{
		"id":     imdb,
		"type":   kind,
		"name":   strings.TrimSpace(name),
		"poster": poster,
	}
	if desc, _ := raw["description"].(string); strings.TrimSpace(desc) != "" {
		meta["description"] = strings.TrimSpace(desc)
	}
	if bg, _ := raw["background"].(string); strings.TrimSpace(bg) != "" {
		meta["background"] = bg
	}
	for _, field := range []string{"releaseInfo", "year"} {
		if value, _ := raw[field].(string); yearPrefix(value) != "" {
			meta["releaseInfo"] = yearPrefix(value)
			break
		}
	}
	if rating, _ := raw["imdbRating"].(string); strings.TrimSpace(rating) != "" {
		meta["imdbRating"] = strings.TrimSpace(rating)
	}
	return []map[string]any{meta}
}

type tmdbSearchEntry struct {
	metas []map[string]any
	until time.Time
}

// Search returns TMDB matches of one kind as Stremio meta previews. Danish
// titles and overviews are preferred. Bare IMDb IDs/URLs use /find, trailing
// years ("Chat 2026") filter via /search/movie or /search/tv (falling back to
// /search/multi when empty so titles such as "Blade Runner 2049" still match),
// and ordinary queries use /search/multi so one call serves both rows.
func (r *tmdbResolver) Search(ctx context.Context, kind, query string) ([]map[string]any, error) {
	if r == nil {
		return nil, errors.New("TMDB is not configured")
	}
	if imdb := extractIMDbQuery(query); imdb != "" {
		return r.cachedSearch("imdb:"+imdb, kind, func() (tmdbSearchEntry, error) {
			return r.searchByIMDb(ctx, imdb)
		})
	}
	if title, year, ok := splitQueryYear(query); ok {
		cacheKey := kind + "\x00year:" + strings.ToLower(title) + ":" + year
		return r.cachedSearch(cacheKey, kind, func() (tmdbSearchEntry, error) {
			entry, err := r.searchByYear(ctx, kind, title, year)
			if err != nil || len(entry.metas) > 0 {
				return entry, err
			}
			return r.searchMulti(ctx, query)
		})
	}
	return r.cachedSearch(strings.ToLower(query), kind, func() (tmdbSearchEntry, error) {
		return r.searchMulti(ctx, query)
	})
}

func (r *tmdbResolver) cachedSearch(key, kind string, fetch func() (tmdbSearchEntry, error)) ([]map[string]any, error) {
	r.mu.Lock()
	cached, ok := r.searches[key]
	r.mu.Unlock()
	if !ok || !time.Now().Before(cached.until) {
		fresh, err := fetch()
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

type tmdbSearchItem struct {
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
}

func (r *tmdbResolver) buildSearchMeta(item tmdbSearchItem, forcedMediaType, forcedID string) (map[string]any, bool) {
	mediaType := item.MediaType
	if forcedMediaType != "" {
		mediaType = forcedMediaType
	}
	var kind, name, date string
	switch mediaType {
	case "movie":
		kind, name, date = "movie", item.Title, item.ReleaseDate
	case "tv":
		kind, name, date = "series", item.Name, item.FirstAirDate
	default:
		return nil, false
	}
	if item.ID <= 0 || strings.TrimSpace(name) == "" {
		return nil, false
	}
	// TMDB's search index sometimes has a date the title page lacks;
	// remember it so playback can still search by title and year.
	r.rememberSearchDate(mediaType, item.ID, date)
	id := tmdbIDPrefix + strconv.Itoa(item.ID)
	if forcedID != "" {
		id = forcedID
	}
	meta := map[string]any{
		"id":          id,
		"type":        kind,
		"name":        name,
		"description": item.Overview,
		"moviedb_id":  item.ID,
	}
	if year := yearPrefix(date); year != "" {
		meta["releaseInfo"] = year
	}
	if strings.HasPrefix(item.Poster, "/") {
		meta["poster"] = "https://image.tmdb.org/t/p/w500" + item.Poster
	}
	if strings.HasPrefix(item.Backdrop, "/") {
		meta["background"] = tmdbImageBase + item.Backdrop
	}
	return meta, true
}

func (r *tmdbResolver) searchByIMDb(ctx context.Context, imdb string) (tmdbSearchEntry, error) {
	var page struct {
		Movies []tmdbSearchItem `json:"movie_results"`
		Shows  []tmdbSearchItem `json:"tv_results"`
	}
	params := url.Values{"external_source": {"imdb_id"}, "language": {"da-DK"}}
	if err := r.getJSON(ctx, "/find/"+url.PathEscape(imdb)+"?"+params.Encode(), &page); err != nil {
		return tmdbSearchEntry{}, err
	}
	metas := make([]map[string]any, 0, len(page.Movies)+len(page.Shows))
	for _, movie := range page.Movies {
		if meta, ok := r.buildSearchMeta(movie, "movie", imdb); ok {
			metas = append(metas, meta)
		}
	}
	for _, show := range page.Shows {
		if meta, ok := r.buildSearchMeta(show, "tv", imdb); ok {
			metas = append(metas, meta)
		}
	}
	return tmdbSearchEntry{metas: metas, until: time.Now().Add(tmdbSearchTTL)}, nil
}

func (r *tmdbResolver) searchByYear(ctx context.Context, kind, title, year string) (tmdbSearchEntry, error) {
	endpoint, mediaType, yearParam := "/search/movie", "movie", "year"
	if kind == "series" {
		endpoint, mediaType, yearParam = "/search/tv", "tv", "first_air_date_year"
	}
	var page struct {
		Results []tmdbSearchItem `json:"results"`
	}
	params := url.Values{
		"query":         {title},
		yearParam:       {year},
		"language":      {"da-DK"},
		"include_adult": {"false"},
		"page":          {"1"},
	}
	if err := r.getJSON(ctx, endpoint+"?"+params.Encode(), &page); err != nil {
		return tmdbSearchEntry{}, err
	}
	metas := make([]map[string]any, 0, len(page.Results))
	for _, item := range page.Results {
		if meta, ok := r.buildSearchMeta(item, mediaType, ""); ok {
			metas = append(metas, meta)
		}
	}
	return tmdbSearchEntry{metas: metas, until: time.Now().Add(tmdbSearchTTL)}, nil
}

func (r *tmdbResolver) searchMulti(ctx context.Context, query string) (tmdbSearchEntry, error) {
	var page struct {
		Results []tmdbSearchItem `json:"results"`
	}
	params := url.Values{"query": {query}, "language": {"da-DK"}, "include_adult": {"false"}, "page": {"1"}}
	if err := r.getJSON(ctx, "/search/multi?"+params.Encode(), &page); err != nil {
		return tmdbSearchEntry{}, err
	}
	metas := make([]map[string]any, 0, len(page.Results))
	for _, result := range page.Results {
		if meta, ok := r.buildSearchMeta(result, "", ""); ok {
			metas = append(metas, meta)
		}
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
