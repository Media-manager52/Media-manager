package stremio

import (
	"context"
	"fmt"
	"io"
	"net/http"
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
