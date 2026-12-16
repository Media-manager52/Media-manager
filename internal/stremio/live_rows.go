package stremio

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	readyMoviesCatalogID         = "ready-movies"
	readySeriesCatalogID         = "ready-series"
	familyPopularMoviesCatalogID = "family-popular-movies"
	familyPopularSeriesCatalogID = "family-popular-series"
	readyCandidatesTTL           = 30 * time.Second
)

type readyCacheEntry struct {
	snap               *catalogSnapshot
	kids               bool
	premeasuredVersion uint64
	premeasuredLen     int
	packsLen           int
	list               []readyCandidate
	until              time.Time
}

type premeasuredSnapshotItem struct {
	imdb string
	film premeasuredFilm
}

// isSeriesRelease reports whether a release name belongs to a TV episode or
// season pack rather than a feature film.
func isSeriesRelease(title string) bool {
	return isSeasonPack(title) || episodeTag.MatchString(title) || namedEpisodeTag.MatchString(title)
}

func premeasuredKind(imdb string, film premeasuredFilm, snap *catalogSnapshot) string {
	if film.Pack != nil {
		return "series"
	}
	if snap != nil {
		if item, ok := snap.Lookup(imdb); ok && (item.Type == "movie" || item.Type == "series") {
			return item.Type
		}
	}
	if isSeriesRelease(film.Release) {
		return "series"
	}
	return "movie"
}

func (a *addon) snapshotPremeasured() (items []premeasuredSnapshotItem, version uint64, packs []savedPack) {
	if a.usenet == nil {
		return nil, 0, nil
	}
	a.usenet.premeasured.mu.Lock()
	version = a.usenet.premeasured.version
	items = make([]premeasuredSnapshotItem, 0, len(a.usenet.premeasured.films))
	for imdb, film := range a.usenet.premeasured.films {
		if film.Release == "" || film.Path == "" {
			continue
		}
		items = append(items, premeasuredSnapshotItem{imdb: imdb, film: film})
	}
	a.usenet.premeasured.mu.Unlock()

	a.usenet.mu.Lock()
	packs = append([]savedPack(nil), a.usenet.history.Packs...)
	a.usenet.mu.Unlock()
	return items, version, packs
}

// liveManifestRows declares dynamic, always-current rows driven by what is
// already instant-ready on the server and what the household watches most.
// Each row is listed only when it actually has titles to show.
func (a *addon) liveManifestRows(ctx context.Context) []map[string]any {
	if a.usenet == nil || a.currentSnapshot() == nil {
		return nil
	}
	extra := []map[string]any{
		{"name": "skip", "isRequired": false},
		{"name": "genre", "isRequired": false},
	}
	rows := []map[string]any{}
	if a.hasReadyCandidate(ctx, "movie") {
		rows = append(rows, map[string]any{"type": "movie", "id": readyMoviesCatalogID, "name": "Klar med det samme · Film", "showInHome": false, "extra": extra})
	}
	if a.hasReadyCandidate(ctx, "series") {
		rows = append(rows, map[string]any{"type": "series", "id": readySeriesCatalogID, "name": "Klar med det samme · Serier", "showInHome": false, "extra": extra})
	}
	if !a.cfg.KidsMode {
		if len(a.familyPopularRanked("movie")) > 0 {
			rows = append(rows, map[string]any{"type": "movie", "id": familyPopularMoviesCatalogID, "name": "Populært i familien · Film", "showInHome": false, "extra": extra})
		}
		if len(a.familyPopularRanked("series")) > 0 {
			rows = append(rows, map[string]any{"type": "series", "id": familyPopularSeriesCatalogID, "name": "Populært i familien · Serier", "showInHome": false, "extra": extra})
		}
	}
	return rows
}

func (a *addon) liveCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	switch {
	case kind == "movie" && catalogID == readyMoviesCatalogID:
		a.serveReadyCatalog(w, r, "movie", extraRaw)
		return true
	case kind == "series" && catalogID == readySeriesCatalogID:
		a.serveReadyCatalog(w, r, "series", extraRaw)
		return true
	case !a.cfg.KidsMode && kind == "movie" && catalogID == familyPopularMoviesCatalogID:
		a.serveFamilyPopularCatalog(w, r, "movie", extraRaw)
		return true
	case !a.cfg.KidsMode && kind == "series" && catalogID == familyPopularSeriesCatalogID:
		a.serveFamilyPopularCatalog(w, r, "series", extraRaw)
		return true
	default:
		return false
	}
}

type readyCandidate struct {
	imdb  string
	name  string
	year  int
	at    time.Time
	media *mediaItem
}

func (a *addon) serveReadyCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	list := a.readyCandidates(r.Context(), kind)
	extra, _ := url.ParseQuery(extraRaw)
	genre := strings.TrimSpace(extra.Get("genre"))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := make([]map[string]any, 0, catalogPageSize)
	for _, c := range list {
		meta, genres := a.liveMetaCard(kind, c.imdb, c.name, c.year, c.media)
		if genre != "" && !hasGenre(genres, genre) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= catalogPageSize {
			break
		}
		metas = append(metas, meta)
	}
	if extraRaw == "" {
		a.queueTitlePages(r.Context(), kind, metas)
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

// hasReadyCandidate answers quickly for manifest.json without stat-ing every
// pre-measured file on the mount: it checks the short cache and the in-memory
// library first, then stops at the first valid prepared file.
func (a *addon) hasReadyCandidate(ctx context.Context, kind string) bool {
	snap := a.currentSnapshot()
	preItems, preVersion, packs := a.snapshotPremeasured()
	a.readyMu.Lock()
	if entry, ok := a.readyCache[kind]; ok && time.Now().Before(entry.until) &&
		entry.snap == snap && entry.kids == a.cfg.KidsMode &&
		entry.premeasuredVersion == preVersion && entry.premeasuredLen == len(preItems) && entry.packsLen == len(packs) {
		a.readyMu.Unlock()
		return len(entry.list) > 0
	}
	a.readyMu.Unlock()

	if a.mm != nil {
		if library, err := a.mm.Library(ctx); err == nil {
			for i := range library.items {
				item := library.items[i]
				if item.Kind != kind || item.PlayableFiles <= 0 {
					continue
				}
				imdb := item.identity("imdb")
				if imdbIDPattern.MatchString(imdb) && a.kidsAllowed(target{Kind: kind, IMDb: imdb}) {
					return true
				}
			}
		}
	}
	if a.usenet != nil {
		for _, entry := range preItems {
			if premeasuredKind(entry.imdb, entry.film, snap) != kind {
				continue
			}
			if !imdbIDPattern.MatchString(entry.imdb) || !a.kidsAllowed(target{Kind: kind, IMDb: entry.imdb}) {
				continue
			}
			if a.usenet.validPrepared(entry.film.Path) {
				return true
			}
		}
		if kind == "series" {
			for _, pack := range packs {
				if pack.Path == "" || !imdbIDPattern.MatchString(pack.IMDb) || !a.kidsAllowed(target{Kind: kind, IMDb: pack.IMDb}) {
					continue
				}
				if a.usenet.validPrepared(pack.Path) {
					return true
				}
			}
		}
	}
	return false
}

func (a *addon) readyCandidates(ctx context.Context, kind string) []readyCandidate {
	snap := a.currentSnapshot()
	preItems, preVersion, packs := a.snapshotPremeasured()
	now := time.Now()
	a.readyMu.Lock()
	if entry, ok := a.readyCache[kind]; ok && now.Before(entry.until) &&
		entry.snap == snap && entry.kids == a.cfg.KidsMode &&
		entry.premeasuredVersion == preVersion && entry.premeasuredLen == len(preItems) && entry.packsLen == len(packs) {
		cached := entry.list
		a.readyMu.Unlock()
		return cached
	}
	a.readyMu.Unlock()

	byID := map[string]readyCandidate{}
	add := func(c readyCandidate) {
		if !imdbIDPattern.MatchString(c.imdb) {
			return
		}
		if !a.kidsAllowed(target{Kind: kind, IMDb: c.imdb}) {
			return
		}
		existing, ok := byID[c.imdb]
		if !ok || c.at.After(existing.at) {
			if existing.media != nil && c.media == nil {
				c.media = existing.media
			}
			byID[c.imdb] = c
		} else if existing.media == nil && c.media != nil {
			existing.media = c.media
			byID[c.imdb] = existing
		}
	}

	// 1. Pre-measured titles with a verified prepared file on the AltMount mount.
	// File checks run after releasing premeasured.mu so mount I/O never blocks
	// concurrent stream opens or pre-measure updates.
	if a.usenet != nil {
		for _, entry := range preItems {
			imdb, film := entry.imdb, entry.film
			if premeasuredKind(imdb, film, snap) != kind {
				continue
			}
			if !imdbIDPattern.MatchString(imdb) || !a.kidsAllowed(target{Kind: kind, IMDb: imdb}) {
				continue
			}
			if !a.usenet.validPrepared(film.Path) {
				continue
			}
			name, year := "", 0
			if film.Pack != nil {
				name, year = film.Pack.Title, film.Pack.Year
			}
			add(readyCandidate{imdb: imdb, name: name, year: year, at: film.CoveredAt})
		}

		// 2. Saved season packs already prepared on disk (series).
		if kind == "series" {
			for _, pack := range packs {
				if pack.Path == "" || !imdbIDPattern.MatchString(pack.IMDb) || !a.kidsAllowed(target{Kind: kind, IMDb: pack.IMDb}) {
					continue
				}
				if !a.usenet.validPrepared(pack.Path) {
					continue
				}
				add(readyCandidate{imdb: pack.IMDb, name: pack.Title, year: pack.Year, at: pack.PreparedAt})
			}
		}
	}

	// 3. Verified titles in the Media Manager library with at least one current
	// AltMount library file (instant playback).
	if a.mm != nil {
		if library, err := a.mm.Library(ctx); err == nil {
			for i := range library.items {
				item := library.items[i]
				if item.Kind != kind {
					continue
				}
				imdb := item.identity("imdb")
				if imdb == "" {
					continue
				}
				if item.PlayableFiles <= 0 {
					if existing, ok := byID[imdb]; ok && existing.media == nil {
						copied := item
						existing.media = &copied
						byID[imdb] = existing
					}
					continue
				}
				copied := item
				add(readyCandidate{imdb: imdb, name: item.Title, year: item.Year, at: item.CreatedAt, media: &copied})
			}
		}
	}

	list := make([]readyCandidate, 0, len(byID))
	for _, c := range byID {
		list = append(list, c)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if !list[i].at.Equal(list[j].at) {
			return list[i].at.After(list[j].at)
		}
		return list[i].imdb < list[j].imdb
	})
	if ctx.Err() != nil {
		return list
	}
	a.readyMu.Lock()
	if a.readyCache == nil {
		a.readyCache = map[string]readyCacheEntry{}
	}
	a.readyCache[kind] = readyCacheEntry{
		snap:               snap,
		kids:               a.cfg.KidsMode,
		premeasuredVersion: preVersion,
		premeasuredLen:     len(preItems),
		packsLen:           len(packs),
		list:               list,
		until:              time.Now().Add(readyCandidatesTTL),
	}
	a.readyMu.Unlock()
	return list
}

type familyPopularTally struct {
	imdb    string
	name    string
	year    int
	plays   int
	viewers map[string]bool
	lastAt  time.Time
}

func (a *addon) serveFamilyPopularCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	ranked := a.familyPopularRanked(kind)
	extra, _ := url.ParseQuery(extraRaw)
	genre := strings.TrimSpace(extra.Get("genre"))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := make([]map[string]any, 0, catalogPageSize)
	for _, t := range ranked {
		meta, genres := a.liveMetaCard(kind, t.imdb, t.name, t.year, nil)
		if genre != "" && !hasGenre(genres, genre) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= catalogPageSize {
			break
		}
		metas = append(metas, meta)
	}
	if extraRaw == "" {
		a.queueTitlePages(r.Context(), kind, metas)
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

func (a *addon) familyPopularRanked(kind string) []*familyPopularTally {
	counts := map[string]*familyPopularTally{}
	record := func(imdb, name, viewer string, year int, at time.Time) {
		if !imdbIDPattern.MatchString(imdb) {
			return
		}
		t := counts[imdb]
		if t == nil {
			t = &familyPopularTally{imdb: imdb, name: name, year: year, viewers: map[string]bool{}}
			counts[imdb] = t
		}
		t.plays++
		if viewer != "" {
			t.viewers[viewer] = true
		}
		if at.After(t.lastAt) {
			t.lastAt = at
			if name != "" {
				t.name = name
			}
			if year > 0 {
				t.year = year
			}
		}
	}

	if a.playback != nil {
		live, history := a.playback.snapshot()
		for _, s := range append(live, history...) {
			if s.Profile == "kids" || s.Kind != kind || s.IMDb == "" {
				continue
			}
			record(s.IMDb, s.Title, s.Viewer, s.Year, s.StartedAt)
		}
	}
	if a.usenet != nil {
		for _, entry := range a.usenet.historyEntries(kind) {
			record(entry.IMDb, entry.Title, "", entry.Year, entry.PlayedAt)
		}
	}

	ranked := make([]*familyPopularTally, 0, len(counts))
	for _, t := range counts {
		ranked = append(ranked, t)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		si := len(ranked[i].viewers)*3 + ranked[i].plays
		sj := len(ranked[j].viewers)*3 + ranked[j].plays
		if si != sj {
			return si > sj
		}
		if !ranked[i].lastAt.Equal(ranked[j].lastAt) {
			return ranked[i].lastAt.After(ranked[j].lastAt)
		}
		return ranked[i].imdb < ranked[j].imdb
	})
	return ranked
}

func (a *addon) liveMetaCard(kind, imdb, fallbackName string, fallbackYear int, media *mediaItem) (map[string]any, []string) {
	if snap := a.currentSnapshot(); snap != nil {
		if item, ok := snap.Lookup(imdb); ok {
			poster := item.Poster
			if poster == "" {
				poster = "https://images.metahub.space/poster/medium/" + imdb + "/img"
			}
			meta := map[string]any{
				"id":     imdb,
				"type":   kind,
				"name":   firstNonEmpty(item.Name, fallbackName, imdb),
				"poster": poster,
			}
			if item.Background != "" {
				meta["background"] = item.Background
			}
			if item.ReleaseInfo != "" {
				meta["releaseInfo"] = item.ReleaseInfo
			} else if fallbackYear > 0 {
				meta["releaseInfo"] = strconv.Itoa(fallbackYear)
			}
			if item.IMDbRating != nil {
				meta["imdbRating"] = fmt.Sprintf("%.1f", *item.IMDbRating)
			}
			if len(item.Genres) > 0 {
				if translated := translateDanishGenres(item.Genres); len(translated) > 0 {
					meta["genres"] = translated
				} else {
					meta["genres"] = item.Genres
				}
			}
			if item.Description != "" {
				meta["description"] = item.Description
			}
			return meta, item.Genres
		}
	}
	if media != nil {
		meta := metaPreview(*media)
		var genres []string
		if media.Metadata != nil {
			genres = media.Metadata.Genres
			if translated := translateDanishGenres(genres); len(translated) > 0 {
				meta["genres"] = translated
			}
		}
		return meta, genres
	}
	meta := map[string]any{
		"id":     imdb,
		"type":   kind,
		"name":   firstNonEmpty(fallbackName, imdb),
		"poster": "https://images.metahub.space/poster/medium/" + imdb + "/img",
	}
	if fallbackYear > 0 {
		meta["releaseInfo"] = strconv.Itoa(fallbackYear)
	}
	return meta, nil
}
