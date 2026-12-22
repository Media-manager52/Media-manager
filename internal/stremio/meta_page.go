package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// errCinemetaNoEntry means Cinemeta answered and does not know the title.
var errCinemetaNoEntry = errors.New("Cinemeta has no entry")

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
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", errCinemetaNoEntry, imdb)
	}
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
		return nil, fmt.Errorf("%w: %s", errCinemetaNoEntry, imdb)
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
	if !a.kidsAllowedIn(r.Context(), target{Kind: kind, IMDb: allowedID}) {
		http.NotFound(w, r)
		return
	}
	body, err := a.contentMeta(r.Context(), kind, id)
	if errors.Is(err, errNoTitle) {
		// Asking again does not help, so do not invite a retry with a 5xx.
		http.NotFound(w, r)
		return
	}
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
	cinemetaErr := err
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
		if errors.Is(err, errNoTitle) && isIMDb && a.cinemeta.base != "" && !errors.Is(cinemetaErr, errCinemetaNoEntry) {
			// Only TMDB answered: Cinemeta may well know the title.
			return nil, fmt.Errorf("no metadata: %w", cinemetaErr)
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
