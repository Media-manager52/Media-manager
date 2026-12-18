package stremio

import (
	"errors"
	"net/http"
)

// snapshotCatalogHasTitles reports whether the current snapshot has a title
// this row can serve. A row that ends up with no titles stays out of the
// manifest until a refresh gives it titles again.
func (a *addon) snapshotCatalogHasTitles(id string) bool {
	snapshot := a.currentSnapshot()
	if snapshot == nil || !snapshot.Has(id) {
		return false
	}
	kind := ""
	if def, ok := a.cat().Lookup(id); ok {
		kind = def.Type
	}
	for _, item := range snapshot.Catalogs[id] {
		if item.ID == "" {
			continue
		}
		if kind == "" || item.Type == "" || item.Type == kind {
			return true
		}
	}
	return false
}

// snapshotCatalogServed reports whether the catalog request belongs to a
// snapshot row. A configured row without titles is served as an empty
// snapshot list instead of falling back to the Media Manager library.
func (a *addon) snapshotCatalogServed(id string) bool {
	snapshot := a.currentSnapshot()
	if snapshot == nil {
		return false
	}
	if snapshot.Has(id) {
		return true
	}
	def, ok := a.cat().Lookup(id)
	return ok && !def.Search
}

func (a *addon) manifest(w http.ResponseWriter, r *http.Request) {
	extra := []map[string]any{{"name": "search"}, {"name": "skip"}}
	run := a.newRowRun(r.Context())
	snapshotMode := a.currentSnapshot() != nil && a.cat() != nil
	catalogs, _ := run.build("library", func() ([]map[string]any, error) {
		rows := []map[string]any{}
		if snapshotMode {
			for _, entry := range a.cat().Manifest(a.currentSnapshot().Genres()) {
				id, _ := entry["id"].(string)
				if run.allowed(id, func() bool {
					return a.snapshotCatalogHasTitles(id) || len(a.snapshotSearchRows(id)) > 0 || a.episodeRowServed(id)
				}) {
					rows = append(rows, entry)
				}
			}
		} else if !a.cfg.KidsMode { // kids without a snapshot (yet) list no library rows
			if a.cat() != nil {
				if a.mm == nil {
					return nil, errors.New("Media Manager library is unavailable")
				}
				library, err := a.mm.Library(r.Context())
				if err != nil {
					return nil, err
				}
				counts, genres := catalogCounts(a.cat(), library)
				for _, entry := range a.cat().Manifest(genres) {
					id, _ := entry["id"].(string)
					if run.allowed(id, func() bool { return counts[id] > 0 }) {
						rows = append(rows, entry)
					}
				}
			}
			rows = append(rows,
				map[string]any{"type": "movie", "id": "mm-movies", "name": "Alle film", "extra": extra},
				map[string]any{"type": "series", "id": "mm-series", "name": "Alle serier", "extra": extra},
			)
		}
		return rows, nil
	})
	catalogs = append(run.rows("family-popular", a.familyPopularManifestRows), catalogs...)
	watchlist, _ := run.build("watchlist/mm-min-liste", func() ([]map[string]any, error) {
		return a.watchlistManifestRowsResult(r.Context())
	})
	catalogs = append(watchlist, catalogs...)
	catalogs = append(catalogs, run.rows("ready-for-you", func() []map[string]any { return a.readyForYouManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("continue-watching", func() []map[string]any { return a.continueWatchingManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("episodes", a.episodeManifestRows)...)
	catalogs = append(catalogs, run.rows("live", func() []map[string]any { return a.liveManifestRows(r.Context()) })...)
	catalogs = append(catalogs, run.rows("tmdb-search", a.tmdbSearchManifestRows)...)
	catalogs = append(catalogs, run.rows("wrestling", a.wrestlingManifestRows)...)
	catalogs = append(catalogs, run.rows("ufc", a.ufcManifestRows)...)
	catalogs = append(catalogs, run.rows("boxing", a.boxingManifestRows)...)
	maxAge := 60
	if r.Context().Err() != nil {
		// A cancelled request must never be cached as an empty manifest.
		markInternalHeader(w, noStoreHeader)
		maxAge = 0
	} else if run.failed > 0 {
		markInternalHeader(w, degradedHeader)
		maxAge = rowFailureMaxAge
	}
	if catalogs == nil {
		catalogs = []map[string]any{}
	}
	description := "Udvalgte film- og serierækker med streaming af Usenet-udgivelser. Når du vælger en titel, søger Media Manager hos dine indexere."
	name := "Media Manager"
	if a.cfg.KidsMode {
		name = "Media Manager Børn"
		description = "Film og serier for børn. Kun titler i børnekatalogerne kan afspilles."
	}
	if a.currentSnapshot() == nil && !a.cfg.KidsMode {
		description = "Dine biblioteksrækker fra Media Manager/Plex plus streaming af Usenet-udgivelser. Titler, du ikke har endnu, kan anmodes om gennem Media Manager."
		if a.usenet != nil {
			description = "Vælg Usenet-udgivelser med oplysninger om danske undertekster, detaljeret lyd- og billedinfo og streaming gennem AltMount. Inkluderer dit bekræftede bibliotek."
		}
	}
	if a.share != nil && !snapshotMode {
		description += " Udgaver på " + a.share.name + " tilbydes som ekstra streams."
		for _, kind := range []string{"movie", "series"} {
			row, ok := run.buildRow("share-"+kind, func() (map[string]any, error) {
				sections, err := a.share.sectionsFor(r.Context(), kind)
				if err != nil {
					return nil, err
				}
				libraries := []string{}
				for _, section := range sections {
					libraries = append(libraries, section.Title)
				}
				shareExtra := []map[string]any{{"name": "search"}, {"name": "skip"}}
				if len(libraries) > 1 {
					shareExtra = append(shareExtra, map[string]any{"name": "genre", "options": libraries})
				}
				return map[string]any{"type": kind, "id": "share-" + kind, "name": a.share.name, "extra": shareExtra}, nil
			})
			if ok {
				catalogs = append(catalogs, row)
			}
		}
	}
	resources := []any{
		"catalog",
		// tmdb: lets Nuvio offer playback for titles opened from its TMDB
		// rows, search, Trakt and Simkl; the addon maps them to IMDb ids.
		map[string]any{"name": "stream", "types": []string{"movie", "series"}, "idPrefixes": a.idPrefixes()},
	}
	resources = append(resources, map[string]any{"name": "meta", "types": []string{"movie", "series"}, "idPrefixes": a.idPrefixes()})
	// A short cache: Nuvio keeps a manifest in its HTTP cache for as long as
	// allowed, so new rows would stay invisible on the TV for an hour.
	writeJSON(w, http.StatusOK, maxAge, map[string]any{
		"id":            a.manifestID(),
		"version":       addonVersion,
		"name":          name,
		"description":   description,
		"logo":          a.logoURL(),
		"types":         []string{"movie", "series"},
		"idPrefixes":    a.idPrefixes(),
		"resources":     resources,
		"catalogs":      catalogs,
		"behaviorHints": map[string]any{"configurable": true, "configurationRequired": false, "adult": false},
	})
}
