package acquisition

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/oldboys"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

// OldBoys filters upload names rather than IMDb ids. Prefer the saved original
// title, as acquisition searches already do, when the client uses a translation.
func oldBoysBrowseInput(in BrowseInput, media catalog.MediaItem) BrowseInput {
	if media.Metadata != nil && strings.TrimSpace(media.Metadata.OriginalTitle) != "" {
		in.Title = media.Metadata.OriginalTitle
	}
	// The year check of browseMatches uses the saved year; search by it too.
	// A saved film without a year has no year check, so none is searched.
	if media.Kind == catalog.KindMovie {
		in.Year = 0
		if media.Year != nil {
			in.Year = *media.Year
		}
	}
	return in
}

// Resolve the same saved identity, original title and aliases for listing and
// the final retrieval check, including choices restored after a restart.
func (s *BrowseService) browseMedia(ctx context.Context, in BrowseInput) (catalog.MediaItem, error) {
	media := catalog.MediaItem{Kind: in.Kind, Title: in.Title, Year: &in.Year, Identities: in.identities()}
	id, found, archived, err := s.Search.Store.MediaIDByIdentities(ctx, in.Kind, media.Identities)
	if err != nil {
		return catalog.MediaItem{}, err
	}
	if found && !archived {
		if media, err = s.Search.Store.GetMedia(ctx, id); err != nil {
			return media, err
		}
	}
	return withPlayerTitles(media, in), nil
}

// withPlayerTitles adds the names the player knows the title by, after the
// saved ones. They only widen what an upload may be called.
func withPlayerTitles(media catalog.MediaItem, in BrowseInput) catalog.MediaItem {
	metadata := catalog.MediaMetadata{}
	if media.Metadata != nil {
		metadata = *media.Metadata
	}
	aliases := append([]catalog.MetadataAlias(nil), metadata.Aliases...)
	for _, name := range []catalog.MetadataAlias{
		{Name: strings.TrimSpace(in.DanishTitle), Language: "da", Source: "player"},
		{Name: strings.TrimSpace(in.EnglishTitle), Language: "en", Source: "player"},
	} {
		if name.Name != "" && !slices.Contains(media.SavedTitles(), name.Name) {
			aliases = append(aliases, name)
		}
	}
	if len(aliases) == len(metadata.Aliases) {
		return media
	}
	metadata.Aliases = aliases
	media.Metadata = &metadata
	return media
}

const (
	// oldBoysBrowseCacheTTL is how long a complete title-only OldBoys result
	// serves every stream list for that title (all episodes share it).
	oldBoysBrowseCacheTTL = 30 * time.Minute
	// oldBoysBrowseRestTimeout bounds the background fetch of pages two to
	// four: three pacing intervals plus the requests, with room for a slower
	// owner-set pacing.
	oldBoysBrowseRestTimeout = 90 * time.Second
	maxOldBoysBrowseCache    = 200
)

// oldBoysBrowseObservations queries the native Danish provider for a stream
// list. OldBoys is searched by name (a film by title and year), returns at
// most 25 rows per page and is paced between requests, so waiting for all
// four pages held the whole list for many seconds while every Newznab indexer
// had answered within a second.
//
// The list therefore gets page one at once. When page one is full, pages two
// to four are fetched in the background and the complete result replaces the
// cached one; partial reports this, so the caller marks the provider deferred
// and the list is cached only briefly. The next open of the title then shows
// every page. The title-only result is cached across episodes.
// oldBoysBrowseFirstPageWait bounds how long a stream list waits for OldBoys'
// first page. OldBoys answers one request per pacing interval, so opening
// several titles in a row queued each list behind the others (10-17 s). After
// the wait the list is shown without OldBoys, reported as partial, and the
// page keeps loading; the next open includes it.
var oldBoysBrowseFirstPageWait = 3 * time.Second

func (s *BrowseService) oldBoysBrowseObservations(ctx context.Context, client *oldboys.Client, integrationID string, in BrowseInput) ([]releases.Observation, bool, error) {
	request := oldBoysBrowseRequest(in)
	key := integrationID + "|" + request.Name + "|" + strconv.Itoa(request.Category)
	s.mu.Lock()
	if cached, ok := s.oldBoysCache[key]; ok && time.Now().Before(cached.until) {
		observations := cloneObservations(cached.observations)
		s.mu.Unlock()
		return observations, cached.partial, nil
	}
	s.mu.Unlock()
	type firstPage struct {
		observations []releases.Observation
		partial      bool
	}
	flight := s.flights.DoChan("oldboys|"+key, func() (any, error) {
		// Detached: the page keeps loading after the list stops waiting.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), oldBoysBrowseRestTimeout)
		defer cancel()
		request.Page = 1
		observations, rows, err := client.ProbeSearch(work, request, indexers.WorkloadBrowse, nil)
		if err != nil {
			return nil, err
		}
		more := rows >= oldboys.PageSize
		// A partial entry stays until the background fetch replaces it; its
		// lifetime only matters if that fetch is lost.
		lifetime := oldBoysBrowseCacheTTL
		if more {
			lifetime = oldBoysBrowseRestTimeout + time.Minute
		}
		s.storeOldBoysBrowse(key, observations, more, lifetime)
		if more {
			go s.finishOldBoysBrowse(client, request, key, cloneObservations(observations), in)
		} else {
			// A list that gave up waiting must not keep hiding this page.
			s.dropBrowseLists(in)
		}
		return firstPage{observations: cloneObservations(observations), partial: more}, nil
	})
	wait := time.NewTimer(oldBoysBrowseFirstPageWait)
	defer wait.Stop()
	select {
	case result := <-flight:
		if result.Err != nil {
			return nil, false, result.Err
		}
		page := result.Val.(firstPage)
		return cloneObservations(page.observations), page.partial, nil
	case <-wait.C:
		return nil, true, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
}

// finishOldBoysBrowse fetches the pages after a full first page, stopping at
// the first short page, a failure or MaxPage, and stores the complete result.
// It runs detached from the viewer's request.
func (s *BrowseService) finishOldBoysBrowse(client *oldboys.Client, request oldboys.SearchRequest, key string, first []releases.Observation, in BrowseInput) {
	ctx, cancel := context.WithTimeout(context.Background(), oldBoysBrowseRestTimeout)
	defer cancel()
	all := append([]releases.Observation(nil), first...)
	for page := 2; page <= oldboys.MaxPage; page++ {
		request.Page = page
		observations, rows, err := client.ProbeSearch(ctx, request, indexers.WorkloadBrowse, nil)
		if err != nil {
			slog.Info("OldBoys stream-list pages stopped early", "page", page, "error", err)
			break
		}
		all = append(all, observations...)
		if rows < oldboys.PageSize {
			break
		}
	}
	s.storeOldBoysBrowse(key, all, false, oldBoysBrowseCacheTTL)
	// Drop cached stream lists built from page one so the next open is
	// rebuilt from the complete OldBoys result.
	s.dropBrowseLists(in)
}

// dropBrowseLists forgets cached stream lists of in's title, under any of its
// titles, so the next open is rebuilt from the newest OldBoys result.
func (s *BrowseService) dropBrowseLists(in BrowseInput) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for cached := range s.cache {
		if cached.Kind == in.Kind && (cached.Title == in.Title || cached.identityKey() == in.identityKey()) {
			delete(s.cache, cached)
		}
	}
}

func (s *BrowseService) storeOldBoysBrowse(key string, observations []releases.Observation, partial bool, lifetime time.Duration) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.oldBoysCache == nil {
		s.oldBoysCache = map[string]oldBoysBrowseCache{}
	}
	if _, exists := s.oldBoysCache[key]; !exists && len(s.oldBoysCache) >= maxOldBoysBrowseCache {
		for oldKey, entry := range s.oldBoysCache {
			if now.After(entry.until) {
				delete(s.oldBoysCache, oldKey)
			}
		}
		if len(s.oldBoysCache) >= maxOldBoysBrowseCache {
			for oldKey := range s.oldBoysCache {
				delete(s.oldBoysCache, oldKey)
				break
			}
		}
	}
	s.oldBoysCache[key] = oldBoysBrowseCache{observations: cloneObservations(observations), until: now.Add(lifetime), partial: partial}
}

func oldBoysBrowseRequest(in BrowseInput) oldboys.SearchRequest {
	title := releases.SearchQueryTitle(in.Title)
	category := oldboys.MovieCategory
	if in.Kind == catalog.KindSeries {
		category = oldboys.SeriesCategory
	}
	// Start with a title shared across episodes. A full series page can
	// trigger a narrower query in oldBoysSeries.
	// A film adds its year. OldBoys matches every word, so the year narrows a
	// common title (all films named like it, over several pages) to that
	// film's uploads, usually on one page. Nothing is lost: an OldBoys upload
	// rarely carries a provider identity (none of 75 sampled rows did), and
	// without one browseMatches already holds a film whose name lacks the
	// requested year.
	if in.Kind == catalog.KindMovie && in.Year > 0 {
		title += " " + strconv.Itoa(int(in.Year))
	}
	return oldboys.SearchRequest{Name: title, Category: category, Page: 1}
}

// wrestlingEventTitle catches wrestling events often listed without the
// promotion's name.
var wrestlingEventTitle = regexp.MustCompile(`(?i)\b(WrestleMania|SummerSlam|Royal Rumble|Survivor Series|Elimination Chamber)\b`)

// oldBoysSportsEvent reports a sports event (wrestling, UFC, boxing) under
// the requested or any saved title. OldBoys is used for films and TV series
// only, so stream lists of sports events never ask it.
func oldBoysSportsEvent(in BrowseInput, media catalog.MediaItem) bool {
	if in.Event != "" {
		return true
	}
	if _, ok := parseBoxingCard(in); ok {
		return true
	}
	for _, title := range append([]string{in.Title}, media.SavedTitles()...) {
		if sportsEventTitle.MatchString(strings.TrimSpace(title)) || wrestlingEventTitle.MatchString(title) {
			return true
		}
		if _, ok := parseFightCard(title); ok {
			return true
		}
	}
	return false
}
