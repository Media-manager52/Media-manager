package stremio

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func (a *addon) catalogDispatch(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("type")
	rest := strings.TrimSuffix(r.PathValue("rest"), ".json")
	catalogID, extraRaw, _ := strings.Cut(rest, "/")
	if a.usenet != nil && ((kind == "movie" && catalogID == "history-movies") || (kind == "series" && catalogID == "history-series")) {
		a.historyCatalog(w, r, kind, extraRaw)
		return
	}
	if a.watchlistCatalog(w, r, kind, catalogID) {
		return
	}
	if a.tmdbSearchCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.boxingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.ufcCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.wrestlingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.episodesCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.familyPopularCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.liveCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.readyForYouCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.continueWatchingCatalog(w, r, kind, catalogID, extraRaw) {
		return
	}
	if a.snapshotCatalogServed(catalogID) {
		mediaType := kind
		if def, ok := a.cat().Lookup(catalogID); ok {
			if !def.servesType(kind) {
				http.NotFound(w, r)
				return
			}
			// A shelf request still lists the titles under their own type.
			mediaType = def.Type
		}
		a.snapshotCatalog(w, r, []string{catalogID}, mediaType, extraRaw, false)
		return
	}
	if rows := a.snapshotSearchRows(catalogID); len(rows) > 0 {
		if def, _ := a.cat().Lookup(catalogID); def.Type != kind {
			http.NotFound(w, r)
			return
		}
		a.snapshotCatalog(w, r, rows, kind, extraRaw, true)
		return
	}
	if a.cfg.KidsMode {
		// Everything below reads the whole Media Manager library or the Plex
		// share, neither of which is filtered for kids.
		http.NotFound(w, r)
		return
	}
	if def, ok := a.cat().Lookup(catalogID); ok {
		if !def.servesType(kind) {
			http.NotFound(w, r)
			return
		}
		a.curatedCatalog(w, r, def, extraRaw)
		return
	}
	if a.share != nil && (kind == "movie" || kind == "series") && catalogID == "share-"+kind {
		a.shareCatalog(w, r, kind, extraRaw)
		return
	}
	if (kind != "movie" || catalogID != "mm-movies") && (kind != "series" || catalogID != "mm-series") {
		http.NotFound(w, r)
		return
	}
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	library, err := a.mm.Library(r.Context())
	if err != nil {
		a.catalogRowFailure(w, r, catalogID, err)
		return
	}
	items := make([]mediaItem, 0, len(library.items))
	for _, item := range library.items {
		if item.Kind == kind && item.identity("imdb") != "" && (search == "" || strings.Contains(strings.ToLower(item.Title), search)) {
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	metas := []map[string]any{}
	for index := max(skip, 0); index < len(items) && len(metas) < catalogPageSize; index++ {
		metas = append(metas, metaPreview(items[index]))
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}
