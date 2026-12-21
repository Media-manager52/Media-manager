package stremio

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func metaPreview(item mediaItem) map[string]any {
	imdb := item.identity("imdb")
	meta := map[string]any{"id": imdb, "type": item.Kind, "name": item.Title, "poster": "https://images.metahub.space/poster/medium/" + imdb + "/img"}
	if item.Year > 0 {
		meta["releaseInfo"] = strconv.Itoa(item.Year)
	}
	if item.Metadata != nil {
		if item.Metadata.PosterURL != "" {
			meta["poster"] = item.Metadata.PosterURL
		}
		if item.Metadata.Overview != "" {
			meta["description"] = item.Metadata.Overview
		}
		if len(item.Metadata.Genres) > 0 {
			meta["genres"] = item.Metadata.Genres
		}
		if rating, _, ok := bestRating(item.Metadata); ok {
			meta["imdbRating"] = fmt.Sprintf("%.1f", rating)
		}
		if runtime := metaRuntime(item.Metadata.RuntimeMinutes); runtime != "" {
			meta["runtime"] = runtime
		}
	}
	return meta
}

func (a *addon) shareCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	ctx, cancel := withBudget(r.Context(), catalogResponseBudget)
	defer cancel()
	var metas []map[string]any
	var err error
	if search := strings.TrimSpace(extra.Get("search")); search != "" {
		if skip == 0 {
			metas, err = a.share.Search(ctx, kind, search)
		}
	} else {
		metas, err = a.share.Catalog(ctx, kind, extra.Get("genre"), skip)
	}
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("Plex")
		}
		a.catalogRowFailure(w, r, "share-"+kind, err)
		return
	}
	if metas == nil {
		metas = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, 300, map[string]any{"metas": metas})
}

// snapshotCatalog serves a prebuilt catalog. Search and skip use the standard
// Stremio catalog extras, so Nuvio can paginate and search without provider
// calls.
// snapshotSearchRows returns the snapshot rows a library search catalog
// covers, or nil when id is not a library search catalog.
func (a *addon) snapshotSearchRows(id string) []string {
	if a.currentSnapshot() == nil {
		return nil
	}
	def, ok := a.cat().Lookup(id)
	if !ok || !def.Search {
		return nil
	}
	for _, library := range a.cat().Libraries() {
		if library.ID != def.Library {
			continue
		}
		rows := []string{}
		for _, row := range library.Rows {
			if a.currentSnapshot().Has(row) {
				rows = append(rows, row)
			}
		}
		return rows
	}
	return nil
}

func (a *addon) snapshotCatalog(w http.ResponseWriter, r *http.Request, catalogIDs []string, kind, extraRaw string, searchOnly bool) {
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	genre := strings.TrimSpace(extra.Get("genre"))
	items := []catalogSnapshotItem{}
	seen := map[string]bool{}
	failedRows := 0
	for _, catalogID := range catalogIDs {
		if searchOnly && search == "" {
			break
		}
		rowItems, failed := a.snapshotRowItemsFor(r.Context(), catalogID, kind, search, genre, seen)
		if failed {
			failedRows++
		}
		for _, item := range rowItems {
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	metas := make([]map[string]any, 0, catalogPageSize)
	for index := max(skip, 0); index < len(items) && len(metas) < catalogPageSize; index++ {
		item := items[index]
		poster := item.Poster
		if poster == "" {
			poster = "https://images.metahub.space/poster/medium/" + item.ID + "/img"
		}
		meta := map[string]any{
			"id":     item.ID,
			"type":   kind,
			"name":   item.Name,
			"poster": poster,
		}
		if item.Background != "" {
			meta["background"] = item.Background
		}
		if item.ReleaseInfo != "" {
			meta["releaseInfo"] = item.ReleaseInfo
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
		metas = append(metas, meta)
	}
	if !searchOnly && extraRaw == "" {
		a.queueTitlePages(r.Context(), kind, metas)
	}
	if r.Context().Err() != nil {
		markInternalHeader(w, noStoreHeader)
		writeJSON(w, http.StatusOK, 0, map[string]any{"metas": metas})
		return
	}
	if failedRows > 0 {
		markInternalHeader(w, degradedHeader)
		writeJSON(w, http.StatusOK, rowFailureMaxAge, map[string]any{"metas": metas})
		return
	}
	writeJSON(w, http.StatusOK, 300, map[string]any{"metas": metas})
}

// snapshotRowItemsFor collects one snapshot row without letting a mapping
// failure drop the other rows of the same catalog answer.
func (a *addon) snapshotRowItemsFor(ctx context.Context, catalogID, kind, search, genre string, seen map[string]bool) (items []catalogSnapshotItem, failed bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			items, failed = nil, true
			a.rowFailed(ctx, "catalog", catalogID, recovered)
		}
	}()
	if a.rowHook != nil {
		a.rowHook("snapshot:" + catalogID)
	}
	if ctx.Err() != nil {
		return nil, false
	}
	local := map[string]bool{}
	for _, item := range a.currentSnapshot().Catalogs[catalogID] {
		if item.Type != "" && item.Type != kind || seen[item.ID] || local[item.ID] {
			continue
		}
		if search != "" && !snapshotMatchesSearch(item, search) {
			continue
		}
		if genre != "" && !hasGenre(item.Genres, genre) {
			continue
		}
		local[item.ID] = true
		items = append(items, item)
	}
	if ctx.Err() != nil {
		return nil, false
	}
	a.rowHealth.clear(catalogID)
	return items, false
}

func snapshotMatchesSearch(item catalogSnapshotItem, search string) bool {
	name := strings.ToLower(item.Name)
	if strings.Contains(name, search) {
		return true
	}
	if imdb := extractIMDbQuery(search); imdb != "" {
		return strings.EqualFold(item.ID, imdb)
	}
	if title, year, ok := splitQueryYear(search); ok {
		return strings.Contains(name, strings.ToLower(title)) && strings.Contains(item.ReleaseInfo, year)
	}
	return false
}
