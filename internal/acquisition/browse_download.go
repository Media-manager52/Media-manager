package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
)

func (s *BrowseService) downloadChoice(ctx context.Context, choice browseChoice, cfg indexerConfig, guard func(context.Context) error) (newznab.NZBPackage, error) {
	if choice.integration.Kind == "oldboys" {
		// A choice restored after a restart can be prepared before any
		// search configured this indexer's pacing and limits.
		if err := s.Search.Scheduler.Configure(choice.integration.ID.String(), indexers.IndexerBudget(choice.integration.Kind, cfg.MinimumIntervalMS, cfg.QueryLimit, cfg.GrabLimit, cfg.BudgetWindow)); err != nil {
			return newznab.NZBPackage{}, err
		}
		client, err := newOldBoysClient(ctx, s.Search.Store, s.Search.Scheduler, s.Search.OldBoysCredentials, choice.integration, s.Search.Transport)
		if err != nil {
			return newznab.NZBPackage{}, err
		}
		return retryBrowseRetrieval(ctx, func() (newznab.NZBPackage, error) {
			return client.GetNZBPackageGuarded(ctx, choice.observation.NativeGUID, guard)
		})
	}
	client, err := s.client(choice.integration, cfg)
	if err != nil {
		return newznab.NZBPackage{}, err
	}
	native, err := newznab.RetrievalID(choice.observation.NativeGUID, cfg.BaseURL)
	if err != nil {
		return newznab.NZBPackage{}, err
	}
	return retryBrowseRetrieval(ctx, func() (newznab.NZBPackage, error) {
		return client.GetNZBPackageFromLocatorGuarded(ctx, native, choice.locator, guard)
	})
}

// Download is called only when the viewer selects a choice. Credentials and
// provider locators stay in this process; the addon receives validated NZB bytes.
func (s *BrowseService) Download(ctx context.Context, token string) ([]byte, string, BrowseInput, error) {
	s.mu.Lock()
	choice, ok := s.choices[token]
	s.mu.Unlock()
	if !ok {
		var err error
		choice, ok, err = s.storedChoice(ctx, token)
		if err != nil {
			return nil, "", BrowseInput{}, err
		}
	}
	if !ok || time.Now().After(choice.expires) {
		return nil, "", BrowseInput{}, ErrBrowseExpired
	}
	// Recheck old choices, including spin-offs and changed calendar mappings,
	// before reserving a grab or asking the provider for any bytes.
	if choice.integration.Kind == "oldboys" {
		media, err := s.browseMedia(ctx, choice.input)
		if err != nil {
			return nil, "", BrowseInput{}, err
		}
		observation := choice.observation
		observation.ParseVersion = "oldboys-v1"
		if !oldBoysMatch(observation, media, choice.input, s.browseNumbering(ctx, media, choice.input)) {
			return nil, "", BrowseInput{}, ErrBrowseExpired
		}
	}
	guard := func(ctx context.Context) error {
		all, e := s.Search.Store.ListIntegrations(ctx)
		if e != nil {
			return e
		}
		for _, i := range all {
			if i.ID == choice.integration.ID && i.Enabled && i.SecretRef == choice.integration.SecretRef && string(i.Config) == string(choice.integration.Config) {
				if i.Kind == "oldboys" {
					return s.Search.Store.ValidateOldBoysSnapshot(ctx, i, false)
				}
				return nil
			}
		}
		return errors.New("indexer configuration changed; refresh the stream list")
	}
	if e := guard(ctx); e != nil {
		return nil, "", BrowseInput{}, e
	}
	var cfg indexerConfig
	if e := json.Unmarshal(choice.integration.Config, &cfg); e != nil {
		return nil, "", BrowseInput{}, e
	}
	meter := backgroundPreparation(ctx)
	source := downloadCacheKey(choice)
	var nzb newznab.NZBPackage
	var e error
	if meter != nil && meter.CacheOnly {
		digest := sha256.Sum256([]byte(source))
		var ok bool
		if s.NZBCache != nil {
			nzb, ok = s.NZBCache.load(fmt.Sprintf("%x", digest))
			nzb.Body = append([]byte(nil), nzb.Body...)
		}
		if !ok {
			return nil, "", BrowseInput{}, ErrBackgroundDeferred
		}
	} else {
		fetch := func(work context.Context) (newznab.NZBPackage, error) {
			// Not cached: a real grab. An indexer whose grabs are used up is
			// not asked (a listed cached upload may have left the cache since).
			if blocked, err := s.grabsUsedUp(work, choice.integration.Name); err != nil || blocked {
				if err == nil {
					err = ErrGrabsUsedUp
				}
				return newznab.NZBPackage{}, err
			}
			return s.downloadChoice(work, choice, cfg, meter.requestGuard(guard))
		}
		nzb, e = s.NZBCache.Get(ctx, source, fetch)
		// A live viewer coalesced onto an in-flight background grab that hit
		// the viewer reserve retries on its own so viewers are never blocked.
		if meter == nil && errors.Is(e, ErrBackgroundDeferred) {
			nzb, e = s.NZBCache.Get(ctx, source, fetch)
		}
	}
	if e != nil {
		return nil, "", BrowseInput{}, e
	}
	// A cache hit never bypasses a disabled/changed provider or a concurrent
	// credential rotation. It simply avoids reserving another real grab.
	if e := guard(ctx); e != nil {
		return nil, "", BrowseInput{}, e
	}
	// Stable across searches and restarts, distinct for different exact payloads.
	title := regexp.MustCompile(`[^a-zA-Z0-9._ -]+`).ReplaceAllString(choice.observation.Title, "_")
	if len(title) > 140 {
		title = title[:140]
	}
	hash := sha256.Sum256(nzb.Body)
	filename := fmt.Sprintf("%s.mm-%x.nzb", title, hash[:12])
	return nzb.Body, filename, choice.input, nil
}
