package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func (s *BrowseService) search(ctx context.Context, in BrowseInput, allowances map[string]postgres.IndexerAllowance, background bool) (BrowseResult, error) {
	releaseSlot, err := s.acquireSearchSlot(ctx, background)
	if err != nil {
		return BrowseResult{}, err
	}
	defer releaseSlot()
	all, err := s.Search.Store.ListIntegrations(ctx)
	if err != nil {
		return BrowseResult{}, err
	}
	media, err := s.browseMedia(ctx, in)
	if err != nil {
		return BrowseResult{}, err
	}
	search := postgres.SearchContext{Media: media, Variant: "default"}
	if in.Kind == catalog.KindSeries {
		search.Variant = fmt.Sprintf("season:%02d:episode:%02d", in.Season, in.Episode)
	}
	result := BrowseResult{Releases: []BrowseRelease{}, Providers: []BrowseProvider{}, ExpiresAt: time.Now().UTC().Add(6 * time.Hour)}
	choices := map[string]browseChoice{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	lanes := make(chan struct{}, browseProviderConcurrency)
	var candidates []browseCandidate
	started := time.Now()
	var timings []browseTiming
	// Providers outlive this call when they miss the soft deadline, so they
	// do not use the caller's context, which ends when the list is answered.
	providerCtx, cancelProviders := context.WithTimeout(context.WithoutCancel(ctx), 35*time.Second)
	pending := map[string]string{} // provider name -> kind, until it answers
	closed := false
	lateComplete := false
	finish := func(i postgres.Integration, provider BrowseProvider, local []browseCandidate, elapsed time.Duration, fresh bool) {
		if fresh && provider.State == "complete" {
			s.storeProviderAnswer(i, in, provider, local)
		}
		mu.Lock()
		delete(pending, i.Name)
		if closed {
			late := provider.State == "complete" && len(local) > 0
			if late {
				lateComplete = true
			}
			mu.Unlock()
			if late {
				s.dropBrowseLists(in)
			}
			return
		}
		defer mu.Unlock()
		result.Providers = append(result.Providers, provider)
		timings = append(timings, browseTiming{name: i.Name, state: provider.State, elapsed: elapsed})
		candidates = append(candidates, s.withoutGrabs(local, allowances)...)
	}
	for _, integration := range all {
		var cfg indexerConfig
		if !integration.Enabled || json.Unmarshal(integration.Config, &cfg) != nil {
			continue
		}
		if integration.Kind != "newznab" && integration.Kind != "oldboys" {
			continue
		}
		if integration.Kind == "newznab" && !cfg.ModeVerified {
			continue
		}
		// OldBoys serves films and TV series only, never sports events.
		if integration.Kind == "oldboys" && oldBoysSportsEvent(in, media) {
			continue
		}
		// An indexer whose grabs are used up is still asked (its queries
		// are a separate budget): uploads whose NZB is cached play without
		// a grab and stay listed; filterBrowseGrabBudgets leaves out the rest.
		if answer, ok := s.providerAnswer(integration, in, result.ExpiresAt); ok {
			finish(integration, answer.provider, answer.candidates, 0, false)
			continue
		}
		mu.Lock()
		pending[integration.Name] = integration.Kind
		mu.Unlock()
		wg.Add(1)
		go func(i postgres.Integration, c indexerConfig) {
			defer wg.Done()
			ctx := providerCtx
			providerStarted := time.Now()
			select {
			case lanes <- struct{}{}:
				defer func() { <-lanes }()
			case <-ctx.Done():
				finish(i, BrowseProvider{Name: i.Name, State: "unavailable"}, nil, time.Since(providerStarted), true)
				return
			}
			provider := BrowseProvider{Name: i.Name, State: "unavailable"}
			var observations []releases.Observation
			var client *newznab.Client
			var e error
			oldBoysPartial := false
			if i.Kind == "oldboys" {
				if budgetErr := s.Search.Scheduler.Configure(i.ID.String(), indexers.IndexerBudget(i.Kind, c.MinimumIntervalMS, c.QueryLimit, c.GrabLimit, c.BudgetWindow)); budgetErr != nil {
					e = budgetErr
				} else {
					native, clientErr := newOldBoysClient(ctx, s.Search.Store, s.Search.Scheduler, s.Search.OldBoysCredentials, i, s.Search.Transport)
					if clientErr != nil {
						e = clientErr
					} else if in.Kind == catalog.KindSeries {
						numbering := s.browseNumbering(ctx, media, in)
						observations, e = s.oldBoysSeries(ctx, native, i, media, in, numbering)
					} else {
						observations, oldBoysPartial, e = s.oldBoysBrowseObservations(ctx, native, i.ID.String(), oldBoysBrowseInput(in, media))
					}
				}
			} else {
				client, e = s.client(i, c)
				if e == nil {
					observations, e = s.browseNewznab(ctx, client, i, c, search, media, in)
				}
			}
			if e == nil && oldBoysPartial {
				// More OldBoys pages are on their way; the list is cached
				// briefly so the next open includes them.
				provider.State = "deferred"
			} else if e == nil {
				provider.State = "complete"
			} else {
				var retry interface{ RetryAt() time.Time }
				if errors.As(e, &retry) {
					provider.State = "deferred"
				}
			}

			// Extended search already includes media attributes on many indexers.
			// Bound optional enrichment to one matching release per provider so
			// opening a title cannot fan out hundreds of API requests. A short
			// budget keeps a slow details/NFO endpoint from delaying playback
			// choices; the unenriched extended-search facts remain usable.
			if e == nil && client != nil && !s.EnrichDetails && client.FetchesNFOInBackground() {
				// Without detail enrichment, a provider whose NFO lists the
				// languages its search answer omits gets that NFO fetched
				// after this answer, so its releases are never late; later
				// opens read the cached facts. Choose the best-ranked release
				// that actually still lacks subtitle metadata.
				if index, ok := s.selectEnrichmentIndex(observations, media, in, i.ID.String(), time.Now().UTC()); ok {
					observations[index] = s.backgroundNFO(client, i.ID.String(), observations[index])
				}
			}
			if e == nil && client != nil && s.EnrichDetails {
				enrichCtx, cancel := context.WithTimeout(ctx, browseEnrichmentTimeout)
				defer cancel()
				if index, ok := s.selectEnrichmentIndex(observations, media, in, i.ID.String(), time.Now().UTC()); ok {
					observations[index] = s.enrichObservation(enrichCtx, client, i.ID.String(), observations[index])
				}
			}
			seen := map[string]bool{}
			var local []browseCandidate
			for _, o := range observations {
				if len(local) >= 300 {
					break
				}
				if seen[o.NativeGUID] {
					continue
				}
				seen[o.NativeGUID] = true
				if releases.FullDiscRelease(o.Title) {
					continue
				}
				o = releases.InferTitleFacts(o, time.Now().UTC())
				if i.Kind == "oldboys" {
					// oldBoysSeries has already checked each episode against the frozen mapping.
					if in.Kind == catalog.KindMovie && !oldBoysBrowseMatches(o, media, in) {
						continue
					}
				} else {
					if !browseMatches(o, media, in) {
						continue
					}
					if _, e := newznab.RetrievalID(o.NativeGUID, c.BaseURL); e != nil {
						continue
					}
				}
				o.Fields = nil // Only exact identity, locator and normalized display facts are retained.
				local = append(local, browseCandidate{
					choice:  browseChoice{input: in, integration: i, observation: o, locator: newznab.DownloadLocatorReference(o.DownloadURL, o.NativeGUID), expires: result.ExpiresAt},
					release: BrowseRelease{Title: o.Title, Indexer: i.Name, Facts: o.Facts, ObservedAt: o.ObservedAt},
				})
			}
			if in.Kind == catalog.KindSeries && i.Kind == "newznab" && len(local) == 0 {
				slog.Debug("series search without eligible releases", "provider", i.Name, "season", in.Season, "episode", in.Episode, "returned", len(observations), "state", provider.State)
			}
			finish(i, provider, local, time.Since(providerStarted), true)
		}(integration, cfg)
	}
	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		cancelProviders()
		close(allDone)
	}()
	waitForBrowseProviders(allDone, started, func() bool {
		mu.Lock()
		defer mu.Unlock()
		if !hasDanishCandidate(candidates) {
			return true
		}
		for _, kind := range pending {
			if kind == "oldboys" && time.Since(started) < oldBoysBrowseFirstPageWait {
				return true
			}
		}
		return false
	})
	mu.Lock()
	closed = true
	for name := range pending {
		result.Providers = append(result.Providers, BrowseProvider{Name: name, State: "deferred"})
		timings = append(timings, browseTiming{name: name, state: "late", elapsed: time.Since(started)})
	}
	candidates = append([]browseCandidate(nil), candidates...)
	mu.Unlock()
	logBrowseTimings(in, time.Since(started), timings)
	sort.Slice(result.Providers, func(i, j int) bool { return result.Providers[i].Name < result.Providers[j].Name })
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i].release, candidates[j].release
		ra, rb := browseRank(a.Facts), browseRank(b.Facts)
		if ra != rb {
			return ra > rb
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Indexer < b.Indexer
	})
	if len(candidates) > 300 {
		candidates = candidates[:300]
	}
	for _, candidate := range candidates {
		token := uuid.NewV4().String()
		candidate.release.ID = token
		choices[token] = candidate.choice
		result.Releases = append(result.Releases, candidate.release)
	}
	s.persistChoices(ctx, choices)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.choices == nil {
		s.choices = map[string]browseChoice{}
		s.cache = map[BrowseInput]browseCache{}
	}
	now := time.Now()
	for k, v := range s.choices {
		if now.After(v.expires) {
			delete(s.choices, k)
		}
	}
	for k, v := range s.cache {
		if now.After(v.until) {
			delete(s.cache, k)
		}
	}
	// Keep the in-memory copy bounded without making the next search fail. An
	// evicted choice is still read back from streaming_choices, so this only
	// costs one database read for a stale player URL.
	for len(s.choices)+len(choices) > maxBrowseChoices {
		oldestKey := ""
		var oldest time.Time
		for key, value := range s.choices {
			if oldestKey == "" || value.expires.Before(oldest) {
				oldestKey, oldest = key, value.expires
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.choices, oldestKey)
	}
	for len(s.cache) >= maxBrowseCache {
		oldestKey := BrowseInput{}
		var oldest time.Time
		found := false
		for key, value := range s.cache {
			if !found || value.until.Before(oldest) {
				oldestKey, oldest, found = key, value.until, true
			}
		}
		if !found {
			break
		}
		delete(s.cache, oldestKey)
	}
	for k, v := range choices {
		s.choices[k] = v
	}
	ttl := 5 * time.Minute
	for _, p := range result.Providers {
		if p.State != "complete" {
			ttl = 30 * time.Second
			break
		}
	}
	mu.Lock()
	outdated := lateComplete
	mu.Unlock()
	if !outdated {
		// A provider that answered after the deadline (while the choices were
		// saved) already made this list incomplete; do not keep it.
		s.cache[in] = browseCache{result: result, until: now.Add(ttl)}
	}
	return result, nil
}
