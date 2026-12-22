package stremio

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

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
	hidden, _ := ctx.Value(teenExclusions{}).(map[string]bool)
	shown := func(imdb string) bool {
		return imdbIDPattern.MatchString(imdb) && !hidden[imdb] && a.kidsAllowed(target{Kind: kind, IMDb: imdb})
	}
	snap := a.currentSnapshot()
	preItems, preVersion, packs := a.snapshotPremeasured()
	a.readyMu.Lock()
	if entry, ok := a.readyCache[kind]; ok && time.Now().Before(entry.until) &&
		entry.snap == snap && entry.kids == a.cfg.KidsMode &&
		entry.premeasuredVersion == preVersion && entry.premeasuredLen == len(preItems) && entry.packsLen == len(packs) {
		a.readyMu.Unlock()
		return slices.ContainsFunc(entry.list, func(c readyCandidate) bool { return !hidden[c.imdb] })
	}
	a.readyMu.Unlock()

	if a.mm != nil {
		if library, err := a.mm.Library(ctx); err == nil {
			for i := range library.items {
				item := library.items[i]
				if item.Kind != kind || item.PlayableFiles <= 0 {
					continue
				}
				if shown(item.identity("imdb")) {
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
			if !shown(entry.imdb) {
				continue
			}
			if a.usenet.offeredPrepared(target{Kind: kind, IMDb: entry.imdb}, entry.film.Release, entry.film.Path) {
				return true
			}
		}
		if kind == "series" {
			for _, pack := range packs {
				if pack.Path == "" || !shown(pack.IMDb) {
					continue
				}
				if a.usenet.offeredPrepared(target{Kind: kind, IMDb: pack.IMDb}, pack.Release, pack.Path) {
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
			if !a.usenet.offeredPrepared(target{Kind: kind, IMDb: imdb}, film.Release, film.Path) {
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
				if !a.usenet.offeredPrepared(target{Kind: kind, IMDb: pack.IMDb}, pack.Release, pack.Path) {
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
