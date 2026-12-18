package metadataproviders

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
)

// Search finds movies and series. Plex answers one page; later pages are empty.
func (source *PlexDiscovery) Search(ctx context.Context, query string, page int) (seerr.SearchPage, error) {
	query = strings.TrimSpace(query)
	if page > 1 || query == "" {
		return seerr.SearchPage{Page: page, TotalPages: 1, Results: []seerr.SearchResult{}}, nil
	}
	var payload plexContainer
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(plexSearchLimit)}, "searchTypes": {"movies,tv"}, "searchProviders": {"discover"}, "includeMetadata": {"1"}}
	if err := source.get(ctx, source.discoverURL(), "/library/search", values, &payload); err != nil {
		return seerr.SearchPage{}, err
	}
	var found []plexItem
	for _, group := range payload.MediaContainer.SearchResults {
		for _, result := range group.SearchResult {
			if plexMediaType(result.Metadata) != "" && len(found) < plexSearchLimit {
				found = append(found, result.Metadata)
			}
		}
	}
	// Search results carry no external ids, so each title is read once (in
	// parallel, cached) to learn its TMDB id. A title without one is left out.
	details := make([]plexItem, len(found))
	var wait sync.WaitGroup
	limit := make(chan struct{}, 6)
	for index := range found {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			if item, err := source.item(ctx, found[index].RatingKey); err == nil {
				details[index] = item
			}
		}(index)
	}
	wait.Wait()
	results := []seerr.SearchResult{}
	seen := map[string]bool{}
	for index, item := range details {
		id := item.tmdbID()
		mediaType := plexMediaType(found[index])
		key := mediaType + ":" + strconv.FormatInt(id, 10)
		if id == 0 || seen[key] {
			continue
		}
		seen[key] = true
		result := seerr.SearchResult{ID: id, MediaType: mediaType, Overview: item.Summary, PosterPath: tmdbImagePath(item.Thumb)}
		if mediaType == "tv" {
			result.Name, result.FirstAirDate = item.displayTitle(), item.OriginallyAvailableAt
		} else {
			result.Title, result.ReleaseDate = item.displayTitle(), item.OriginallyAvailableAt
		}
		results = append(results, result)
	}
	return seerr.SearchPage{Page: 1, TotalPages: 1, TotalResults: len(results), Results: results}, nil
}

// match finds the Plex title for a TMDB id and proves it lists that id.
func (source *PlexDiscovery) match(ctx context.Context, mediaType string, tmdbID int64) (plexItem, error) {
	plexType := "1"
	if mediaType == "tv" {
		plexType = "2"
	} else if mediaType != "movie" {
		return plexItem{}, ErrIdentityUnavailable
	}
	if tmdbID <= 0 {
		return plexItem{}, ErrIdentityUnavailable
	}
	var payload plexContainer
	values := url.Values{"type": {plexType}, "guid": {"tmdb://" + strconv.FormatInt(tmdbID, 10)}}
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/matches", values, &payload); err != nil {
		return plexItem{}, err
	}
	for _, candidate := range payload.MediaContainer.Metadata {
		if plexMediaType(candidate) != mediaType {
			continue
		}
		item, err := source.item(ctx, candidate.RatingKey)
		if err != nil {
			return plexItem{}, err
		}
		if item.tmdbID() == tmdbID {
			return item, nil
		}
	}
	return plexItem{}, ErrIdentityUnavailable
}
