package stremio

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type tmdbEventResult struct {
	ID          int     `json:"id"`
	Title       string  `json:"title"`
	Overview    string  `json:"overview"`
	Poster      string  `json:"poster_path"`
	Backdrop    string  `json:"backdrop_path"`
	ReleaseDate string  `json:"release_date"`
	Popularity  float64 `json:"popularity"`
}

// wrestlingEvents lists the promotion's aired events, newest first: from
// Wikipedia's event list when configured, else from TMDB alone.
func (a *addon) wrestlingEvents(ctx context.Context, p wrestlingPromotion, now time.Time) ([]map[string]any, error) {
	if a.wrestling.wikiURL != "" && p.Wiki != "" {
		return a.wrestlingWikiRow(ctx, p, now)
	}
	return a.wrestlingTMDBEvents(ctx, p, now)
}

// wrestlingTMDBPool is every TMDB entry of the promotion's company (discover
// lags, so searches by name and year add to it).
func (a *addon) wrestlingTMDBPool(ctx context.Context, p wrestlingPromotion, now time.Time) (map[int]tmdbEventResult, error) {
	today := now.UTC().Format("2006-01-02")
	seen := map[int]tmdbEventResult{}
	var firstErr error
	add := func(results []tmdbEventResult) {
		for _, result := range results {
			if result.ID > 0 {
				seen[result.ID] = result
			}
		}
	}
	for page := 1; page <= wrestlingDiscoverPages; page++ {
		var body struct {
			Results []tmdbEventResult `json:"results"`
		}
		params := url.Values{"with_companies": {strconv.Itoa(p.Company)}, "sort_by": {"primary_release_date.desc"}, "primary_release_date.lte": {today}, "include_adult": {"false"}, "page": {strconv.Itoa(page)}}
		if err := a.tmdb.getJSON(ctx, "/discover/movie?"+params.Encode(), &body); err != nil {
			firstErr = err
			break
		}
		add(body.Results)
	}
	for _, query := range p.Queries {
		for _, year := range []int{now.Year(), now.Year() - 1} {
			var body struct {
				Results []tmdbEventResult `json:"results"`
			}
			params := url.Values{"query": {query + " " + strconv.Itoa(year)}, "primary_release_year": {strconv.Itoa(year)}, "include_adult": {"false"}}
			if err := a.tmdb.getJSON(ctx, "/search/movie?"+params.Encode(), &body); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			add(body.Results)
		}
	}
	return seen, firstErr
}

// wrestlingTMDBEvents is the row from TMDB alone (no Wikipedia configured).
func (a *addon) wrestlingTMDBEvents(ctx context.Context, p wrestlingPromotion, now time.Time) ([]map[string]any, error) {
	today := now.UTC().Format("2006-01-02")
	seen, firstErr := a.wrestlingTMDBPool(ctx, p, now)
	best := map[string]tmdbEventResult{}
	for _, result := range seen {
		if !wrestlingEventListed(p, result, today) {
			continue
		}
		key := wrestlingEventKey(result.Title)
		current, ok := best[key]
		// Keep the entry with artwork, then the more popular one.
		if !ok || (current.Backdrop == "") != (result.Backdrop == "") && result.Backdrop != "" ||
			(current.Backdrop == "") == (result.Backdrop == "") && result.Popularity > current.Popularity {
			best[key] = result
		}
	}
	events := make([]tmdbEventResult, 0, len(best))
	for _, result := range best {
		events = append(events, result)
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].ReleaseDate != events[j].ReleaseDate {
			return events[i].ReleaseDate > events[j].ReleaseDate
		}
		return events[i].Title < events[j].Title
	})
	if len(events) > wrestlingEventLimit {
		events = events[:wrestlingEventLimit]
	}
	metas := make([]map[string]any, len(events))
	var wg sync.WaitGroup
	lanes := make(chan struct{}, 6)
	for i, event := range events {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lanes <- struct{}{}
			defer func() { <-lanes }()
			metas[i] = a.wrestlingEventMeta(ctx, event)
		}()
	}
	wg.Wait()
	if len(metas) == 0 {
		return nil, firstErr
	}
	return metas, nil
}

// wrestlingEventListed keeps aired events of this promotion, not side shows,
// documentaries without artwork or other promotions on the same company
// (WWE owns AAA).
func wrestlingEventListed(p wrestlingPromotion, event tmdbEventResult, today string) bool {
	title := strings.TrimSpace(event.Title)
	return p.Prefix.MatchString(title) && !wrestlingSideShow.MatchString(title) &&
		len(event.ReleaseDate) == 10 && event.ReleaseDate <= today && event.Poster != ""
}

// wrestlingEventMeta prefers the IMDb id, which Nuvio's other addons and
// watch history know; a title TMDB has no IMDb link for keeps its tmdb: id.
func (a *addon) wrestlingEventMeta(ctx context.Context, event tmdbEventResult) map[string]any {
	id := tmdbIDPrefix + strconv.Itoa(event.ID)
	if entry, err := a.tmdb.tmdbTitle(ctx, "movie", event.ID); err == nil && imdbIDPattern.MatchString(entry.imdb) {
		id = entry.imdb
	}
	meta := map[string]any{"id": id, "type": "movie", "name": event.Title, "poster": "https://image.tmdb.org/t/p/w500" + event.Poster, "releaseInfo": event.ReleaseDate[:4]}
	if event.Backdrop != "" {
		meta["background"] = tmdbImageBase + event.Backdrop
	}
	if overview := strings.TrimSpace(event.Overview); overview != "" {
		meta["description"] = overview
	}
	return meta
}

// wrestlingWeekly lists the promotion's weekly shows with TMDB artwork.
func (a *addon) wrestlingWeekly(ctx context.Context, p wrestlingPromotion) ([]map[string]any, error) {
	metas := make([]map[string]any, 0, len(p.Weekly))
	var firstErr error
	for _, show := range p.Weekly {
		meta := map[string]any{"id": show.IMDb, "type": "series", "name": show.Name, "poster": "https://images.metahub.space/poster/medium/" + show.IMDb + "/img"}
		var body struct {
			Shows []struct {
				Overview     string `json:"overview"`
				Poster       string `json:"poster_path"`
				Backdrop     string `json:"backdrop_path"`
				FirstAirDate string `json:"first_air_date"`
			} `json:"tv_results"`
		}
		if err := a.tmdb.getJSON(ctx, "/find/"+url.PathEscape(show.IMDb)+"?external_source=imdb_id", &body); err != nil {
			firstErr = err
		} else if len(body.Shows) > 0 {
			found := body.Shows[0]
			if found.Poster != "" {
				meta["poster"] = "https://image.tmdb.org/t/p/w500" + found.Poster
			}
			if found.Backdrop != "" {
				meta["background"] = tmdbImageBase + found.Backdrop
			}
			if overview := strings.TrimSpace(found.Overview); overview != "" {
				meta["description"] = overview
			}
			if len(found.FirstAirDate) >= 4 {
				meta["releaseInfo"] = found.FirstAirDate[:4] + "–"
			}
		}
		metas = append(metas, meta)
	}
	return metas, firstErr
}

// wrestlingCollection is the "Kampsport" Nuvio collection (wrestling, UFC, boxing): a tile per
// promotion with its big events and weekly shows as tabs. The tile shows the
// newest event's backdrop.
func (a *addon) wrestlingCollection(ctx context.Context) (nuvioCollection, bool) {
	return a.wrestlingCollectionWithArt(ctx, a.loadArtManifest())
}

func (a *addon) wrestlingCollectionWithArt(ctx context.Context, art map[string]artEntry) (nuvioCollection, bool) {
	collection := nuvioCollection{ID: nuvioWrestlingCollectionID, Title: "Kampsport", FocusGlowEnabled: true, ViewMode: "TABBED_GRID", Folders: []nuvioFolder{}}
	for _, p := range wrestlingPromotions {
		if !a.wrestlingEnabled() {
			break
		}
		folder := nuvioFolder{ID: "mm-wrestling-" + p.ID, Title: p.Name, TileShape: "LANDSCAPE", CoverEmoji: "🤼", Sources: []nuvioSource{
			{Provider: "addon", AddonID: a.manifestID(), Type: p.Name, CatalogID: wrestlingEventsRowID(p)},
			{Provider: "addon", AddonID: a.manifestID(), Type: p.Name, CatalogID: wrestlingWeeklyRowID(p)},
		}}
		if !a.hasCompleteArt(folder.ID, art) {
			for _, meta := range a.wrestlingMetas(ctx, p, "movie") {
				if background, _ := meta["background"].(string); background != "" {
					folder.CoverImageURL, folder.HeroBackdropURL, folder.CoverEmoji = background, background, ""
					break
				}
			}
		}
		collection.Folders = append(collection.Folders, folder)
	}
	if folder, ok := a.ufcFolderWithArt(ctx, art); ok {
		collection.Folders = append(collection.Folders, folder)
	}
	if folder, ok := a.boxingFolder(); ok {
		collection.Folders = append(collection.Folders, folder)
	}
	return collection, len(collection.Folders) > 0
}
