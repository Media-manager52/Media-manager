package acquisition

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

// browseNewznab performs a season-wide Newznab search once and reuses it for
// later episodes. A season query is intentionally attempted first because it
// can return the complete season or a pack; if that provider only returns
// episode-specific results, the exact episode request is used as a fallback.
func (s *BrowseService) browseNewznab(ctx context.Context, client *newznab.Client, i postgres.Integration, c indexerConfig, search postgres.SearchContext, media catalog.MediaItem, in BrowseInput) ([]releases.Observation, error) {
	if card, ok := parseBoxingCard(in); ok {
		return s.searchBoxing(ctx, client, card)
	}
	if in.Kind == catalog.KindMovie && sportsEventTitle.MatchString(strings.TrimSpace(media.Title)) {
		return s.searchSportsEvent(ctx, client, media)
	}
	if dates := in.airDates(); in.Kind == catalog.KindSeries && len(dates) > 0 && sportsTitle(media, in) != "" {
		return s.searchSportsEpisode(ctx, client, sportsTitle(media, in), dates[0])
	}
	if in.Kind != catalog.KindSeries || in.Season < 1 {
		return s.searchNewznab(ctx, client, i, c, search)
	}
	key := i.ID.String() + "|" + in.identityKey() + "|" + strconv.Itoa(int(in.Season))
	now := time.Now()
	s.mu.Lock()
	cached, hasCache := s.seasonCache[key]
	var cachedObservations []releases.Observation
	if hasCache && now.Before(cached.until) {
		cachedObservations = cloneObservations(cached.observations)
	}
	s.mu.Unlock()
	if hasCache && now.Before(cached.until) {
		if seasonHasEpisode(cachedObservations, media, in) {
			return cachedObservations, nil
		}
		// The cached season may only contain packs or a different episode.
		// Ask for the exact episode, then merge it into the season cache.
		exact, err := s.searchNewznab(ctx, client, i, c, search)
		if err != nil {
			return nil, err
		}
		s.mergeSeasonCache(key, exact, now)
		return exact, nil
	}
	seasonSearch := search
	seasonSearch.Variant = workflows.SeasonVariant(in.Season)
	season, seasonErr := s.searchNewznab(ctx, client, i, c, seasonSearch)
	if seasonErr == nil {
		s.storeSeasonCache(key, season, now)
		if seasonHasEpisode(season, media, in) {
			return season, nil
		}
	}
	exact, err := s.searchNewznab(ctx, client, i, c, search)
	if err != nil {
		return nil, err
	}
	if seasonErr == nil {
		s.mergeSeasonCache(key, exact, now)
	}
	return exact, nil
}

func (s *BrowseService) searchNewznab(ctx context.Context, client *newznab.Client, i postgres.Integration, c indexerConfig, search postgres.SearchContext) ([]releases.Observation, error) {
	request := buildRequest(search, c)
	request.Extended = true
	// A viewer list reads one page while someone waits for it; larger pages
	// are for acquisition searches only.
	if request.Limit > defaultSearchPageLimit {
		request.Limit = defaultSearchPageLimit
	}
	return client.BrowseSearch(ctx, request)
}

func (s *BrowseService) client(i postgres.Integration, c indexerConfig) (*newznab.Client, error) {
	if err := s.Search.Scheduler.Configure(i.ID.String(), indexers.NewznabBudget(c.MinimumIntervalMS, c.QueryLimit, c.GrabLimit, c.BudgetWindow)); err != nil {
		return nil, err
	}
	secret, err := s.Search.ResolveSecret(i.SecretRef)
	if err != nil {
		return nil, err
	}
	return newznab.New(newznab.Config{IndexerID: i.ID.String(), BaseURL: c.BaseURL, APIKey: secret, AllowHTTP: c.AllowHTTP, Timeout: 20 * time.Second}, s.Search.Scheduler, s.Search.Transport)
}
