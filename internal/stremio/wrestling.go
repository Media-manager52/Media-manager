package stremio

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The Wrestling collection: one tile per promotion, each with its big events
// (TMDB lists PLEs and PPVs as movies) and its weekly shows (IMDb series).
// Rows are built live from TMDB and cached, so new events appear by
// themselves; Media Manager already finds both kinds on Usenet.

const (
	nuvioWrestlingCollectionID = "media-manager-wrestling"
	wrestlingRowTTL            = 6 * time.Hour
	wrestlingErrorTTL          = 15 * time.Minute
	wrestlingEventLimit        = 60
	// TMDB's discover index lags: on 2026-11-29 it missed WWE Crown Jewel
	// 2026 (Nov 7) while search found it, so both are asked.
	wrestlingDiscoverPages = 2
)

type wrestlingShow struct {
	IMDb string
	Name string
}

type wrestlingPromotion struct {
	ID      string
	Name    string
	Company int // TMDB production company
	// Queries are searched as "<query> <year>" for this and last year.
	Queries []string
	Prefix  *regexp.Regexp
	Weekly  []wrestlingShow
	// Wiki is Wikipedia's list of the promotion's events.
	Wiki string
}

var wrestlingPromotions = []wrestlingPromotion{
	{
		ID: "wwe", Name: "WWE", Company: 146598, Wiki: "List_of_WWE_pay-per-view_and_livestreaming_supercards",
		Queries: []string{"WWE", "NXT"},
		Prefix:  regexp.MustCompile(`(?i)^(?:WWE|NXT)\b`),
		Weekly: []wrestlingShow{
			{"tt0185103", "WWE Raw"},
			{"tt0227972", "WWE SmackDown"},
			{"tt1601141", "WWE NXT"},
		},
	},
	{
		ID: "aew", Name: "AEW", Company: 119828, Wiki: "List_of_All_Elite_Wrestling_pay-per-view_events",
		Queries: []string{"AEW"},
		Prefix:  regexp.MustCompile(`(?i)^AEW\b`),
		Weekly: []wrestlingShow{
			{"tt10691888", "AEW Dynamite"},
			{"tt27776045", "AEW Collision"},
		},
	},
}

// wrestlingSideShow marks TMDB entries that are not the event itself: pre and
// post shows, countdowns, AEW Buy-In/Zero Hour, press conferences.
var wrestlingSideShow = regexp.MustCompile(`(?i)\b(?:countdown|pre[ -]?show|post[ -]?show|kick[ -]?off|buy[ -]?in|zero hour|tailgate brawl|press conference|media day|weigh[ -]?ins?)\b`)

var wrestlingTitleNoise = regexp.MustCompile(`[^a-z0-9]+`)

// wrestlingEventKey folds TMDB's duplicate entries of one event together
// ("NXT Stand & Deliver 2026" and "WWE NXT Stand & Deliver 2026").
func wrestlingEventKey(title string) string {
	key := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(title)), "wwe ")
	return wrestlingTitleNoise.ReplaceAllString(key, "")
}

func wrestlingEventsRowID(p wrestlingPromotion) string { return "wrestling-" + p.ID + "-events" }
func wrestlingWeeklyRowID(p wrestlingPromotion) string { return "wrestling-" + p.ID + "-weekly" }

func (a *addon) wrestlingEnabled() bool { return a.tmdb != nil && !a.cfg.KidsMode }

func (a *addon) wrestlingManifestRows() []map[string]any {
	if !a.wrestlingEnabled() {
		return nil
	}
	rows := []map[string]any{}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	for _, p := range wrestlingPromotions {
		rows = append(rows,
			// Each promotion is its own shelf (Discover Type), so its two
			// rows keep the short names its Kampsport tile shows as tabs.
			map[string]any{"type": p.Name, "id": wrestlingEventsRowID(p), "name": "Store shows", "showInHome": false, "extra": extra},
			map[string]any{"type": p.Name, "id": wrestlingWeeklyRowID(p), "name": "Ugentlige shows", "showInHome": false, "extra": extra},
		)
	}
	return rows
}

func wrestlingRow(catalogID string) (wrestlingPromotion, string, bool) {
	for _, p := range wrestlingPromotions {
		switch catalogID {
		case wrestlingEventsRowID(p):
			return p, "movie", true
		case wrestlingWeeklyRowID(p):
			return p, "series", true
		}
	}
	return wrestlingPromotion{}, "", false
}

// wrestlingCatalog reports whether catalogID is a wrestling row and answers it.
func (a *addon) wrestlingCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	p, rowKind, ok := wrestlingRow(catalogID)
	if !ok {
		return false
	}
	if !a.wrestlingEnabled() || (kind != rowKind && kind != p.Name) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, err := a.wrestlingMetasWithError(r.Context(), p, rowKind)
	if skip > 0 {
		// Each row is one page; Nuvio asks for more only past its end.
		metas = nil
	}
	if metas == nil {
		metas = []map[string]any{}
	}
	maxAge := int(time.Hour.Seconds())
	if err != nil {
		if r.Context().Err() != nil {
			markInternalHeader(w, noStoreHeader)
			maxAge = 0
		} else if a.catalogRowDegraded(w, r, catalogID, err) {
			maxAge = rowFailureMaxAge
		}
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"metas": metas})
	return true
}

type wrestlingRowEntry struct {
	metas  []map[string]any
	until  time.Time
	reason string
}

type wrestlingCache struct {
	mu    sync.Mutex
	rows  map[string]wrestlingRowEntry
	locks sync.Map
	// wikiURL is Wikipedia's API; empty lists events from TMDB alone.
	wikiURL string
	events  map[string]wrestlingWikiEvent // by id, for meta and streams
}

func (a *addon) wrestlingMetas(ctx context.Context, p wrestlingPromotion, kind string) []map[string]any {
	metas, err := a.wrestlingMetasWithError(ctx, p, kind)
	if err != nil {
		logf("wrestling %s %s: %v", p.ID, kind, err)
	}
	return metas
}

func (a *addon) wrestlingMetasWithError(ctx context.Context, p wrestlingPromotion, kind string) ([]map[string]any, error) {
	key := p.ID + ":" + kind
	lock, _ := a.wrestling.locks.LoadOrStore(key, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	a.wrestling.mu.Lock()
	cached, ok := a.wrestling.rows[key]
	a.wrestling.mu.Unlock()
	if ok && time.Now().Before(cached.until) {
		if cached.reason != "" {
			return cached.metas, errors.New(cached.reason)
		}
		return cached.metas, nil
	}
	build, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	var metas []map[string]any
	var err error
	if kind == "movie" {
		metas, err = a.wrestlingEvents(build, p, time.Now())
	} else {
		metas, err = a.wrestlingWeekly(build, p)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	reason := ""
	ttl := wrestlingRowTTL
	if err != nil || len(metas) == 0 {
		ttl = wrestlingErrorTTL
		if err != nil {
			reason = err.Error()
		} else {
			reason = "no titles"
		}
		if ok && len(cached.metas) > 0 {
			metas = cached.metas // keep the last good row through a TMDB outage
		}
	}
	a.wrestling.mu.Lock()
	if a.wrestling.rows == nil {
		a.wrestling.rows = map[string]wrestlingRowEntry{}
	}
	a.wrestling.rows[key] = wrestlingRowEntry{metas: metas, until: time.Now().Add(ttl), reason: reason}
	a.wrestling.mu.Unlock()
	if reason != "" {
		return metas, errors.New(reason)
	}
	return metas, nil
}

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
