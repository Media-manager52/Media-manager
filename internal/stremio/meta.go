package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Series meta: Cinemeta's episode list (IMDb data) plus the episodes TheTVDB
// already knows but IMDb does not yet. Small Danish shows are often added to
// IMDb late or never (Jul på Hindsgavl had S01E01 only while TVDB listed two
// seasons), and Nuvio/Stremio can only open episodes the meta lists.
//
// Both profiles provide movie and series metadata without requiring another
// addon. Cinemeta is preferred for IMDb episode numbering; TMDB is the fallback
// and handles TMDB-native IDs. TVDB optionally extends aligned Cinemeta lists.

var imdbIDPattern = regexp.MustCompile(`^tt\d{5,10}$`)

const (
	metaCacheTTL      = 6 * time.Hour
	metaErrorCacheTTL = 10 * time.Minute
	metaClientMaxAge  = 3600
	metaFetchTimeout  = 10 * time.Second
	tvdbMaxPages      = 10
	tvdbCacheCapacity = 256
)

type tvdbEpisode struct {
	Season   int
	Number   int
	Name     string
	Aired    string // YYYY-MM-DD
	Overview string
	Image    string
	Runtime  int
}

type tvdbEpisodesEntry struct {
	episodes []tvdbEpisode
	err      error
	until    time.Time
}

type tvdbClient struct {
	base   string
	key    string
	client *http.Client

	mu         sync.Mutex
	token      string
	tokenUntil time.Time
	cache      map[string]tvdbEpisodesEntry
}

func newTVDBClient(base, key string, client *http.Client) *tvdbClient {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	key = strings.TrimSpace(key)
	if base == "" || key == "" {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: metaFetchTimeout}
	}
	return &tvdbClient{base: base, key: key, client: client, cache: map[string]tvdbEpisodesEntry{}}
}

var errTVDBUnauthorized = errors.New("TVDB rejected the token")

func (c *tvdbClient) login(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Now().Before(c.tokenUntil) {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()
	body, _ := json.Marshal(map[string]string{"apikey": c.key})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("TVDB")
		}
		return "", fmt.Errorf("TVDB login: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TVDB login returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&envelope); err != nil || envelope.Data.Token == "" {
		return "", fmt.Errorf("TVDB login returned no token")
	}
	c.mu.Lock()
	// TVDB tokens last a month; renew daily so a long-running container never
	// holds an expired one.
	c.token, c.tokenUntil = envelope.Data.Token, time.Now().Add(24*time.Hour)
	c.mu.Unlock()
	return envelope.Data.Token, nil
}

func (c *tvdbClient) get(ctx context.Context, path string, into any) error {
	ctx, cancel := withBudget(ctx, metaFetchTimeout)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.login(ctx)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := c.client.Do(request)
		if err != nil {
			if isTimeout(ctx, err) {
				warnTimeout("TVDB")
			}
			return fmt.Errorf("TVDB: %w", err)
		}
		if response.StatusCode == http.StatusUnauthorized && attempt == 0 {
			response.Body.Close()
			c.mu.Lock()
			c.token = ""
			c.mu.Unlock()
			continue
		}
		defer response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			return errNotOnTVDB
		}
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("TVDB %s returned HTTP %d", strings.SplitN(path, "?", 2)[0], response.StatusCode)
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(into); err != nil {
			return fmt.Errorf("TVDB returned invalid JSON: %w", err)
		}
		return nil
	}
	return errTVDBUnauthorized
}

var errNotOnTVDB = errors.New("not on TVDB")

// Episodes returns TVDB's aired-order episodes for an IMDb series ID. A
// series TVDB doesn't know returns no episodes and no error.
func (c *tvdbClient) Episodes(ctx context.Context, imdb string) ([]tvdbEpisode, error) {
	c.mu.Lock()
	cached, ok := c.cache[imdb]
	c.mu.Unlock()
	if ok && time.Now().Before(cached.until) && (cached.err != nil || time.Until(cached.until) > titleRefreshAhead) {
		return cached.episodes, cached.err
	}
	ctx, cancel := withBudget(ctx, metaFetchTimeout)
	defer cancel()
	episodes, err := c.fetchEpisodes(ctx, imdb)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, errNotOnTVDB) {
		episodes, err = nil, nil
	}
	ttl := metaCacheTTL
	if err != nil {
		ttl = metaErrorCacheTTL
	}
	c.mu.Lock()
	c.storeEpisodesLocked(imdb, tvdbEpisodesEntry{episodes: episodes, err: err, until: time.Now().Add(ttl)})
	c.mu.Unlock()
	return episodes, err
}

func (c *tvdbClient) storeEpisodesLocked(imdb string, entry tvdbEpisodesEntry) {
	if _, exists := c.cache[imdb]; !exists && len(c.cache) >= tvdbCacheCapacity {
		now := time.Now()
		for key, cached := range c.cache {
			if !now.Before(cached.until) {
				delete(c.cache, key)
			}
		}
		for len(c.cache) >= tvdbCacheCapacity {
			for key := range c.cache {
				delete(c.cache, key)
				break
			}
		}
	}
	c.cache[imdb] = entry
}

func (c *tvdbClient) fetchEpisodes(ctx context.Context, imdb string) ([]tvdbEpisode, error) {
	var search struct {
		Data []struct {
			Series *struct {
				ID int `json:"id"`
			} `json:"series"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/search/remoteid/"+url.PathEscape(imdb), &search); err != nil {
		return nil, err
	}
	seriesID := 0
	for _, hit := range search.Data {
		if hit.Series != nil && hit.Series.ID > 0 {
			seriesID = hit.Series.ID
			break
		}
	}
	if seriesID == 0 {
		return nil, errNotOnTVDB
	}
	episodes := []tvdbEpisode{}
	for page := 0; page < tvdbMaxPages; page++ {
		var envelope struct {
			Data struct {
				Episodes []struct {
					SeasonNumber int     `json:"seasonNumber"`
					Number       int     `json:"number"`
					Name         *string `json:"name"`
					Aired        *string `json:"aired"`
					Overview     *string `json:"overview"`
					Image        *string `json:"image"`
					Runtime      *int    `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next *string `json:"next"`
			} `json:"links"`
		}
		path := "/series/" + strconv.Itoa(seriesID) + "/episodes/official?page=" + strconv.Itoa(page)
		if err := c.get(ctx, path, &envelope); err != nil {
			return nil, err
		}
		for _, raw := range envelope.Data.Episodes {
			episode := tvdbEpisode{Season: raw.SeasonNumber, Number: raw.Number}
			if raw.Name != nil {
				episode.Name = strings.TrimSpace(*raw.Name)
			}
			if raw.Aired != nil {
				episode.Aired = strings.TrimSpace(*raw.Aired)
			}
			if raw.Overview != nil {
				episode.Overview = strings.TrimSpace(*raw.Overview)
			}
			if raw.Image != nil {
				episode.Image = strings.TrimSpace(*raw.Image)
			}
			if raw.Runtime != nil {
				episode.Runtime = *raw.Runtime
			}
			episodes = append(episodes, episode)
		}
		if envelope.Links.Next == nil || *envelope.Links.Next == "" {
			break
		}
	}
	return episodes, nil
}

// RawMeta returns Cinemeta's full meta object, untouched, so the addon can
// pass every field through and only extend the episode list.
func (c cinemeta) RawMeta(ctx context.Context, kind, imdb string) (map[string]any, error) {
	if c.base == "" || c.client == nil {
		return nil, errors.New("Cinemeta is not configured")
	}
	ctx, cancel := withBudget(ctx, metaFetchTimeout)
	defer cancel()
	endpoint := strings.TrimRight(c.base, "/") + "/meta/" + url.PathEscape(kind) + "/" + url.PathEscape(imdb) + ".json"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Stremio/1.0")
	response, err := c.client.Do(request)
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("Cinemeta")
		}
		return nil, fmt.Errorf("Cinemeta is unreachable: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Cinemeta returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Meta map[string]any `json:"meta"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("Cinemeta returned invalid JSON: %w", err)
	}
	if name, _ := envelope.Meta["name"].(string); strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("Cinemeta has no entry for %s", imdb)
	}
	return envelope.Meta, nil
}

func (a *addon) meta(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	id := strings.TrimSuffix(r.PathValue("id"), ".json")
	if kind == "movie" && ufcIDPattern.MatchString(id) {
		a.ufcMetaResponse(w, r, id)
		return
	}
	if kind == "movie" && wrestlingIDPattern.MatchString(id) {
		a.wrestlingMetaResponse(w, r, id)
		return
	}
	if kind == "movie" && boxingIDPattern.MatchString(id) {
		a.boxingMetaResponse(w, id)
		return
	}
	if (kind != "movie" && kind != "series") || (!imdbIDPattern.MatchString(id) && !tmdbKeyPattern.MatchString(id)) {
		http.NotFound(w, r)
		return
	}
	allowedID := id
	if a.cfg.KidsMode && tmdbKeyPattern.MatchString(id) {
		var err error
		allowedID, err = a.tmdb.streamID(r.Context(), kind, id)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
			return
		}
	}
	if !a.kidsAllowed(target{Kind: kind, IMDb: allowedID}) {
		http.NotFound(w, r)
		return
	}
	body, err := a.contentMeta(r.Context(), kind, id)
	if err != nil {
		logf("meta %s: %v", id, err)
		// Not 404: the app treats any failure as "try the next meta addon".
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(metaClientMaxAge))
	_, _ = w.Write(body)
}

func (a *addon) contentMeta(ctx context.Context, kind, id string) ([]byte, error) {
	return a.loadTitlePage(ctx, kind, id, false)
}

func (a *addon) fetchTitlePage(ctx context.Context, kind, id string, background bool) ([]byte, error) {
	providerCtx, cancel := context.WithTimeout(ctx, metaFetchTimeout)
	defer cancel()
	isIMDb := imdbIDPattern.MatchString(id)
	var (
		episodes   []tvdbEpisode
		tvdbErr    error
		tvdbDone   = make(chan struct{})
		danish     tmdbDanishMeta
		danishErr  error
		danishDone = make(chan struct{})
	)
	go func() {
		defer close(tvdbDone)
		if kind == "series" && a.tvdb != nil && isIMDb {
			episodes, tvdbErr = a.tvdb.Episodes(providerCtx, id)
		}
	}()
	danishCtx, danishCancel := context.WithCancel(providerCtx)
	defer danishCancel()
	wantDanish := isIMDb && a.tmdb != nil && a.cinemeta.base != "" && a.cinemeta.client != nil
	go func() {
		defer close(danishDone)
		if wantDanish {
			var hint int
			if item, ok := a.currentSnapshot().Lookup(id); ok && item.Type == kind {
				hint = item.TMDBID
			}
			danish, danishErr = a.tmdb.danishMeta(danishCtx, kind, id, hint)
		}
	}()
	var meta map[string]any
	var err error
	if isIMDb {
		meta, err = a.cinemeta.RawMeta(providerCtx, kind, id)
	} else {
		err = errors.New("TMDB metadata requested")
	}
	fromCinemeta := err == nil
	if !fromCinemeta {
		danishCancel()
	}
	<-danishDone
	ttl := metaCacheTTL
	if !fromCinemeta {
		if background {
			return nil, err
		}
		fallbackCtx, fallbackCancel := context.WithTimeout(ctx, 25*time.Second)
		defer fallbackCancel()
		meta, err = a.tmdb.FullMeta(fallbackCtx, kind, id)
		ttl = metaErrorCacheTTL
		if err != nil && kind == "movie" {
			if item, ok := a.currentSnapshot().Lookup(id); ok && (item.Type == "" || item.Type == kind) {
				meta = map[string]any{"name": item.Name, "poster": item.Poster, "description": item.Description, "genres": item.Genres, "releaseInfo": item.ReleaseInfo}
				err = nil
			}
		}
		if err != nil {
			return nil, err
		}
	}
	meta["id"], meta["type"] = id, kind
	if fromCinemeta && wantDanish {
		if danishErr != nil {
			logf("meta %s: TMDB: %v", id, danishErr)
		} else {
			applyDanishMeta(meta, danish)
		}
	}
	// Cinemeta already identifies the seasons. Fetch their Danish text while
	// TVDB checks for missing episodes, then request only newly added seasons.
	localize := kind == "series" && fromCinemeta && wantDanish && danishErr == nil && danish.TMDBID > 0
	var seasons []int
	var localized map[seasonEpisodeKey]tmdbDanishEpisode
	epBudget := 4 * time.Second
	lookup := func(numbers []int) map[seasonEpisodeKey]tmdbDanishEpisode {
		start := time.Now()
		epCtx, stop := context.WithTimeout(ctx, epBudget)
		defer stop()
		eps, complete := a.tmdb.DanishEpisodes(epCtx, danish.TMDBID, numbers)
		epBudget -= time.Since(start)
		if !complete {
			ttl = metaErrorCacheTTL
		}
		return eps
	}
	if localize {
		seasons = videoSeasons(meta)
		localized = lookup(seasons)
	}
	<-tvdbDone
	added := 0
	if tvdbErr != nil {
		// Cinemeta alone is still a complete answer; serve it unextended.
		logf("meta %s: TVDB: %v", id, tvdbErr)
	} else if len(episodes) > 0 {
		added = addMissingEpisodes(meta, id, episodes, time.Now())
	}
	if added > 0 {
		logf("meta %s: added %d episode(s) from TVDB", id, added)
	}
	applyDanishEpisodes(meta, localized)
	if added > 0 && localize {
		all := videoSeasons(meta)
		if len(all) > len(seasons) && len(all) <= maxDanishSeasons {
			extra := slices.DeleteFunc(all, func(n int) bool { return slices.Contains(seasons, n) })
			applyDanishEpisodes(meta, lookup(extra))
		}
	}
	body, err := json.Marshal(map[string]any{"meta": meta})
	if err != nil {
		return nil, err
	}
	if tvdbErr != nil || (fromCinemeta && danishErr != nil) {
		ttl = metaErrorCacheTTL
	}
	if ctx.Err() == nil && (!background || ttl == metaCacheTTL) {
		a.metaCache.put(kind+":"+id, body, ttl)
	}
	return body, nil
}

// applyDanishMeta overlays Danish title, plot and genres from TMDB onto a
// Cinemeta meta object without touching episode lists, IDs, ratings, cast,
// links, trailers, or existing artwork.
func applyDanishMeta(meta map[string]any, overlay tmdbDanishMeta) {
	if overlay.Name != "" {
		meta["name"] = overlay.Name
	}
	if overlay.Description != "" {
		meta["description"] = overlay.Description
	}
	if len(overlay.Genres) > 0 {
		genres := make([]string, len(overlay.Genres))
		copy(genres, overlay.Genres)
		meta["genres"] = genres
	} else if overlay.matched {
		if translated := translateDanishGenres(meta["genres"]); len(translated) > 0 {
			meta["genres"] = translated
		}
	}
	if overlay.Poster != "" && upgradeableMetaArt(meta["poster"]) {
		meta["poster"] = overlay.Poster
	}
	if overlay.Background != "" && upgradeableMetaArt(meta["background"]) {
		meta["background"] = overlay.Background
	}
	if overlay.Logo != "" && upgradeableMetaArt(meta["logo"]) {
		meta["logo"] = overlay.Logo
	}
}

func videoSeasons(meta map[string]any) []int {
	raw, _ := meta["videos"].([]any)
	if len(raw) == 0 {
		return nil
	}
	seen := map[int]bool{}
	seasons := []int{}
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		season := metaInt(video["season"])
		if season >= 1 && !seen[season] {
			seen[season] = true
			seasons = append(seasons, season)
		}
	}
	return seasons
}

// applyDanishEpisodes overlays Danish episode names, overviews and HD still
// thumbnails from TMDB onto Cinemeta's video list without altering IDs,
// numbering, ordering or release dates.
func applyDanishEpisodes(meta map[string]any, episodes map[seasonEpisodeKey]tmdbDanishEpisode) {
	if len(episodes) == 0 {
		return
	}
	raw, _ := meta["videos"].([]any)
	for _, entry := range raw {
		video, _ := entry.(map[string]any)
		if video == nil {
			continue
		}
		key := seasonEpisodeKey{season: metaInt(video["season"]), episode: metaInt(video["episode"])}
		ep, ok := episodes[key]
		if !ok {
			continue
		}
		if ep.Name != "" && !isGenericEpisodeName(ep.Name) {
			video["name"] = ep.Name
			if _, hasTitle := video["title"]; hasTitle {
				video["title"] = ep.Name
			}
		} else if ep.Name != "" && emptyMetaString(video["name"]) {
			video["name"] = ep.Name
		}
		if ep.Overview != "" {
			video["overview"] = ep.Overview
			if _, hasDesc := video["description"]; hasDesc {
				video["description"] = ep.Overview
			}
		}
		if ep.Still != "" && upgradeableMetaArt(video["thumbnail"]) {
			video["thumbnail"] = ep.Still
		}
	}
}

var genericEpisodePattern = regexp.MustCompile(`(?i)^(?:episode|afsnit|ep\.?)\s*\d+$`)

func isGenericEpisodeName(name string) bool {
	return genericEpisodePattern.MatchString(strings.TrimSpace(name))
}

func metaInt(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func emptyMetaString(value any) bool {
	s, ok := value.(string)
	return !ok || strings.TrimSpace(s) == ""
}

// upgradeableMetaArt reports whether an artwork field is missing or still uses
// Cinemeta's low-resolution Metahub thumbnail, so TMDB's w780/w1280 artwork
// can upgrade it without clobbering bespoke non-Metahub artwork.
func upgradeableMetaArt(value any) bool {
	if emptyMetaString(value) {
		return true
	}
	s, _ := value.(string)
	return strings.Contains(strings.ToLower(s), "metahub.space/")
}

var danishGenreNames = map[string]string{
	"action":             "Action",
	"action & adventure": "Action og eventyr",
	"adventure":          "Eventyr",
	"animation":          "Animation",
	"biography":          "Biografi",
	"comedy":             "Komedie",
	"crime":              "Krimi",
	"documentary":        "Dokumentar",
	"drama":              "Drama",
	"family":             "Familie",
	"fantasy":            "Fantasy",
	"film-noir":          "Film noir",
	"game-show":          "Quizshow",
	"history":            "Historie",
	"horror":             "Gyser",
	"kids":               "Børn",
	"music":              "Musik",
	"musical":            "Musical",
	"mystery":            "Mysterium",
	"news":               "Nyheder",
	"reality":            "Reality",
	"reality-tv":         "Reality",
	"romance":            "Romantik",
	"sci-fi":             "Science Fiction",
	"sci-fi & fantasy":   "Sci-Fi og fantasy",
	"science fiction":    "Science Fiction",
	"short":              "Kortfilm",
	"soap":               "Sæbeopera",
	"sport":              "Sport",
	"talk":               "Talkshow",
	"talk-show":          "Talkshow",
	"thriller":           "Thriller",
	"tv movie":           "TV-Film",
	"war":                "Krig",
	"war & politics":     "Krig og politik",
	"western":            "Western",
}

func translateDanishGenres(raw any) []string {
	var source []string
	switch list := raw.(type) {
	case []string:
		source = list
	case []any:
		source = make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				source = append(source, s)
			}
		}
	default:
		return nil
	}
	if len(source) == 0 {
		return nil
	}
	translated := make([]string, 0, len(source))
	for _, genre := range source {
		trimmed := strings.TrimSpace(genre)
		if trimmed == "" {
			continue
		}
		if da, ok := danishGenreNames[strings.ToLower(trimmed)]; ok {
			translated = append(translated, da)
		} else {
			translated = append(translated, trimmed)
		}
	}
	return translated
}

// addMissingEpisodes appends TVDB episodes that Cinemeta's list lacks and
// returns how many it added. It is deliberately conservative, because IMDb
// and TVDB sometimes number a show differently (seasons by year, cartoon
// segments counted as episodes, talk shows with partial lists), and a wrong
// guess shows the same episode twice or a fake one:
//   - TVDB must have most of Cinemeta's episodes under the same numbers, aired
//     on the same days (within dateSlack);
//   - it only extends the list past its end, in time as well as in number:
//     later episodes of a season Cinemeta has (that season's shared episodes
//     must agree on dates too) and seasons after Cinemeta's last one, aired no
//     earlier than Cinemeta's last episode;
//   - no specials (season 0), no episodes without an air date or more than a
//     year ahead.
func addMissingEpisodes(meta map[string]any, imdb string, episodes []tvdbEpisode, now time.Time) int {
	const dateSlack = 3 * 24 * time.Hour
	videos, _ := meta["videos"].([]any)
	type key = [2]int
	cinemetaDate := map[key]time.Time{}
	have := map[key]bool{}
	lastEpisode := map[int]int{}
	lastSeasonDate := map[int]time.Time{}
	var lastDate time.Time
	lastSeason := 0
	for _, raw := range videos {
		video, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		season, okSeason := jsonInt(video["season"])
		episode, okEpisode := jsonInt(video["episode"])
		if !okSeason || !okEpisode || season <= 0 {
			continue
		}
		k := key{season, episode}
		have[k] = true
		lastEpisode[season] = max(lastEpisode[season], episode)
		lastSeason = max(lastSeason, season)
		if released, _ := video["released"].(string); len(released) >= 10 {
			if day, err := time.Parse("2006-01-02", released[:10]); err == nil {
				cinemetaDate[k] = day
				if day.After(lastSeasonDate[season]) {
					lastSeasonDate[season] = day
				}
				if day.After(lastDate) {
					lastDate = day
				}
			}
		}
	}
	// A meta without dated, numbered episodes is not one this can check.
	if lastSeason == 0 || lastDate.IsZero() {
		return 0
	}
	tvdbDate := map[key]time.Time{}
	for _, episode := range episodes {
		if day, err := time.Parse("2006-01-02", episode.Aired); err == nil {
			tvdbDate[key{episode.Season, episode.Number}] = day
		}
	}
	// Per season (and overall): episodes both sources date, and how many of
	// those agree.
	compared, agreed := map[int]int{}, map[int]int{}
	numbered := 0
	for k := range have {
		day, onTVDB := tvdbDate[k]
		if onTVDB {
			numbered++
		}
		ours, dated := cinemetaDate[k]
		if !onTVDB || !dated {
			continue
		}
		compared[k[0]]++
		diff := day.Sub(ours)
		if diff < 0 {
			diff = -diff
		}
		if diff <= dateSlack {
			agreed[k[0]]++
		}
	}
	totalCompared, totalAgreed := 0, 0
	for season, count := range compared {
		totalCompared += count
		totalAgreed += agreed[season]
	}
	if numbered*10 < len(have)*8 || totalCompared == 0 || totalAgreed*10 < totalCompared*8 {
		return 0
	}
	seasonAgrees := func(season int) bool {
		return compared[season] > 0 && agreed[season]*10 >= compared[season]*8
	}
	horizon := now.AddDate(1, 0, 0)
	additions := []map[string]any{}
	for _, episode := range episodes {
		k := key{episode.Season, episode.Number}
		if episode.Season <= 0 || episode.Number <= 0 || have[k] {
			continue
		}
		aired, err := time.Parse("2006-01-02", episode.Aired)
		if err != nil || aired.After(horizon) {
			continue
		}
		known, seasonKnown := lastEpisode[episode.Season]
		switch {
		case seasonKnown && episode.Number > known && seasonAgrees(episode.Season) && !aired.Before(lastSeasonDate[episode.Season]):
		case !seasonKnown && episode.Season > lastSeason && !aired.Before(lastDate):
		default:
			continue
		}
		have[k] = true
		video := map[string]any{
			"id":       fmt.Sprintf("%s:%d:%d", imdb, episode.Season, episode.Number),
			"season":   episode.Season,
			"episode":  episode.Number,
			"number":   episode.Number,
			"released": aired.UTC().Format("2006-01-02T15:04:05.000Z"),
		}
		name := episode.Name
		if name == "" || strings.EqualFold(name, "TBA") {
			name = fmt.Sprintf("Afsnit %d", episode.Number)
		}
		video["name"], video["title"] = name, name
		if episode.Overview != "" && !strings.EqualFold(episode.Overview, "TBA") {
			video["overview"], video["description"] = episode.Overview, episode.Overview
		}
		if episode.Image != "" {
			video["thumbnail"] = episode.Image
		}
		if episode.Runtime > 0 {
			video["runtime"] = strconv.Itoa(episode.Runtime) + " min"
		}
		additions = append(additions, video)
	}
	if len(additions) == 0 {
		return 0
	}
	for _, video := range additions {
		videos = append(videos, video)
	}
	sort.SliceStable(videos, func(i, j int) bool {
		left, _ := videos[i].(map[string]any)
		right, _ := videos[j].(map[string]any)
		ls, _ := jsonInt(left["season"])
		rs, _ := jsonInt(right["season"])
		if ls != rs {
			return ls < rs
		}
		le, _ := jsonInt(left["episode"])
		re, _ := jsonInt(right["episode"])
		return le < re
	})
	meta["videos"] = videos
	return len(additions)
}

func jsonInt(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		return int(number), number == float64(int(number))
	case int:
		return number, true
	case json.Number:
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	}
	return 0, false
}

// wrestlingTitle matches the shows Media Manager searches by air date; keep it
// in step with Media Manager's sportsEventTitle.
var wrestlingTitle = regexp.MustCompile(`(?i)^(WWE|AEW|NXT|TNA|ROH|NJPW|UFC|Bellator|PFL)\b`)

// episodeAiredAt returns the title page's name and one episode's broadcast
// time for a wrestling show, or "" when the show is not one or the time is
// unknown. known says the search title already names a wrestling show; else
// only a cached title page is read, so ordinary series cost no extra request.
func (a *addon) episodeAiredAt(ctx context.Context, t target, known bool) (string, string) {
	var body []byte
	var err error
	if known {
		body, err = a.contentMeta(ctx, "series", t.IMDb)
	} else if cached, ok := a.metaCache.get("series:" + t.IMDb); ok {
		body = cached
	} else {
		return "", ""
	}
	if err != nil {
		return "", ""
	}
	var page struct {
		Meta struct {
			Name   string `json:"name"`
			Videos []struct {
				Season   int    `json:"season"`
				Episode  int    `json:"episode"`
				Released string `json:"released"`
			} `json:"videos"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &page) != nil || (!known && !wrestlingTitle.MatchString(strings.TrimSpace(page.Meta.Name))) {
		return "", ""
	}
	for _, video := range page.Meta.Videos {
		if video.Season == t.Season && video.Episode == t.Episode {
			if _, err := time.Parse(time.RFC3339, video.Released); err == nil {
				return page.Meta.Name, video.Released
			}
		}
	}
	return "", ""
}
