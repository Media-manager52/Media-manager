package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// tmdbResolver resolves an IMDb ID to a title and year for titles that are not
// in the curated snapshot. Cinemeta is not reliably reachable from this host,
// so the stream handler must not depend on it for catalog playback.
type tmdbResolver struct {
	base        string
	token       string
	tokenSource func(context.Context) (string, error)
	client      *http.Client
	mu          sync.Mutex
	cache       map[string]tmdbCacheEntry
	// searches caches TMDB multi-search pages by lower-case query.
	searches map[string]tmdbSearchEntry
	// searchDates keeps dates seen in search results ("movie:123"), used
	// when the title page itself has none.
	searchDates map[string]string
	gate        tmdbGate
}

// tmdbGate pauses requests after a 429 so the resolver does not hammer TMDB.
// The wait doubles from base on repeated 429s, up to max.
type tmdbGate struct {
	mu      sync.Mutex
	next    time.Time
	backoff time.Duration
	base    time.Duration // tests shorten these
	max     time.Duration
}

func (g *tmdbGate) wait(ctx context.Context) error {
	g.mu.Lock()
	wait := time.Until(g.next)
	g.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (g *tmdbGate) answered(limited bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !limited {
		g.backoff = 0
		return
	}
	base := g.base
	if base <= 0 {
		base = time.Second
	}
	limit := g.max
	if limit <= 0 {
		limit = 5 * time.Minute
	}
	g.backoff = min(max(2*g.backoff, base), limit)
	if until := time.Now().Add(g.backoff); until.After(g.next) {
		g.next = until
	}
	logf("TMDB rate limit, waiting %s", g.backoff)
}

type tmdbCacheEntry struct {
	meta     cinemetaMeta
	danish   tmdbDanishMeta                         // set for "da:" title-page overlays; separate from English meta
	episodes map[seasonEpisodeKey]tmdbDanishEpisode // set for "da-season:" episode overlays
	imdb     string                                 // set for TMDB-to-IMDb lookups; empty means TMDB has no link
	until    time.Time
}

const officialTMDBBase = "https://api.themoviedb.org/3"

func (cfg config) tmdbResolver() *tmdbResolver {
	base := strings.TrimRight(strings.TrimSpace(cfg.TMDBBaseURL), "/")
	token := strings.TrimSpace(cfg.TMDBToken)
	source := cfg.websiteTMDBToken
	client := &http.Client{Timeout: 12 * time.Second}
	if token == "" {
		if base != officialTMDBBase || source == nil {
			return nil
		}
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	if base == "" {
		return nil
	}
	return &tmdbResolver{base: base, token: token, tokenSource: source, client: client, cache: map[string]tmdbCacheEntry{}}
}

// cancelReadCloser keeps the request's deadline context alive until the body
// is closed, so a slow body read is bounded too.
type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}

func (r *tmdbResolver) do(req *http.Request) (*http.Response, error) {
	ctx, cancel := withBudget(req.Context(), min(tmdbRequestBudget, dependencyBudget()))
	req = req.WithContext(ctx)
	token := r.token
	if token == "" {
		value, err := r.tokenSource(ctx)
		token = strings.TrimSpace(value)
		if err != nil || token == "" {
			cancel()
			if isTimeout(ctx, err) {
				warnTimeout("TMDb")
			}
			return nil, fmt.Errorf("TMDB credential unavailable")
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if err := r.gate.wait(ctx); err != nil {
		cancel()
		if isTimeout(ctx, err) {
			warnTimeout("TMDb")
		}
		return nil, err
	}
	response, err := r.client.Do(req)
	if err != nil {
		cancel()
		if isTimeout(ctx, err) {
			warnTimeout("TMDb")
		}
		return nil, err
	}
	r.gate.answered(response.StatusCode == http.StatusTooManyRequests)
	if response.Body == nil {
		cancel()
	} else {
		response.Body = &cancelReadCloser{ReadCloser: response.Body, cancel: cancel}
	}
	return response, nil
}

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
			meta.Year = yearPrefix(payload.Shows[0].FirstAirDate)
		}
	} else if len(payload.Movies) > 0 {
		movie := payload.Movies[0]
		meta.Name = searchName(movie.Title, movie.OriginalTitle, movie.OriginalLanguage)
		meta.original = meta.Name != movie.Title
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

// nordicOriginalLanguages are the languages whose own name Danish and Nordic
// uploads use. TMDB's find endpoint answers with the English name, so
// Badehotellet came back as "Seaside Hotel" and the search found only British
// Channel 4 copies with burned-in English subtitles, while every Danish upload
// and OldBoys' complete seasons are named Badehotellet.
var nordicOriginalLanguages = map[string]bool{"da": true, "sv": true, "no": true, "nb": true, "nn": true}

// searchName picks the name releases are uploaded under: the original name for
// Nordic titles, otherwise TMDB's English name (scene names for Korean or
// French titles are English, not the original script).
func searchName(name, original, language string) string {
	if original = strings.TrimSpace(original); original != "" && nordicOriginalLanguages[strings.ToLower(language)] {
		return original
	}
	return name
}

func yearPrefix(value string) string {
	if len(value) >= 4 {
		if _, err := strconv.Atoi(value[:4]); err == nil {
			return value[:4]
		}
	}
	return ""
}

// tmdbDateFallbacks holds the other dates TMDB keeps for a title. Brand-new
// Danish TV (e.g. a TV 2 documentary added on its premiere day) often has an
// empty release_date or first_air_date while the regional release or the
// season air date is already filled in.
type tmdbDateFallbacks struct {
	ReleaseDates struct {
		Results []struct {
			Dates []struct {
				Date string `json:"release_date"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
	LastAirDate string `json:"last_air_date"`
	Seasons     []struct {
		Number  int    `json:"season_number"`
		AirDate string `json:"air_date"`
	} `json:"seasons"`
}

// date returns primary when it is a date, else the earliest fallback date
// (YYYY-MM-DD), or "" when TMDB has none.
func (f tmdbDateFallbacks) date(section, primary string) string {
	if yearPrefix(primary) != "" {
		return primary
	}
	earliest := ""
	consider := func(value string) {
		if len(value) >= 10 {
			value = value[:10]
		}
		if yearPrefix(value) != "" && len(value) == 10 && (earliest == "" || value < earliest) {
			earliest = value
		}
	}
	if section == "tv" {
		for _, season := range f.Seasons {
			if season.Number > 0 {
				consider(season.AirDate)
			}
		}
		if earliest == "" {
			consider(f.LastAirDate)
		}
		return earliest
	}
	for _, result := range f.ReleaseDates.Results {
		for _, release := range result.Dates {
			consider(release.Date)
		}
	}
	return earliest
}

// titleDate is the title's own date, else another date TMDB keeps for it,
// else the date its search result showed.
func (r *tmdbResolver) titleDate(section string, id int, primary string, fallbacks tmdbDateFallbacks) string {
	if date := fallbacks.date(section, primary); date != "" {
		return date
	}
	return r.searchDate(section, id)
}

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
		Title        string `json:"title"`
		Name         string `json:"name"`
		ReleaseDate  string `json:"release_date"`
		FirstAirDate string `json:"first_air_date"`
		IMDb         string `json:"imdb_id"`
		External     struct {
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
		entry.meta = cinemetaMeta{Name: payload.Name, Year: yearPrefix(r.titleDate(section, tmdbID, payload.FirstAirDate, payload.tmdbDateFallbacks))}
	} else {
		entry.meta = cinemetaMeta{Name: payload.Title, Year: yearPrefix(r.titleDate(section, tmdbID, payload.ReleaseDate, payload.tmdbDateFallbacks))}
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
