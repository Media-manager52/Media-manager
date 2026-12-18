package stremio

import (
	"net/http"
	"net/url"
	"strconv"
)

// episodeRow resolves a catalog id to an episode row: a library's own row
// or one of the combined home rows.
func (a *addon) episodeRow(id string) (library, mode string, days int, ok bool) {
	switch id {
	case newEpisodesRowID:
		return "", episodesNew, 30, true
	case upcomingEpisodesRowID:
		return "", episodesUpcoming, 365, true
	}
	if a.cat() == nil {
		return "", "", 0, false
	}
	def, found := a.cat().Lookup(id)
	if !found || def.Episodes == "" {
		return "", "", 0, false
	}
	return def.Library, def.Episodes, def.Days, true
}

func (a *addon) episodesCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	library, mode, days, ok := a.episodeRow(catalogID)
	if !ok || a.episodes == nil {
		return false
	}
	served := kind == "series"
	if def, found := a.cat().Lookup(catalogID); found && def.servesType(kind) {
		served = true // a library's own episode row, asked for by its shelf
	}
	if !served {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	cards := a.episodeCards(library, mode, days)
	metas := make([]map[string]any, 0, catalogPageSize)
	for index := max(skip, 0); index < len(cards) && len(metas) < catalogPageSize; index++ {
		metas = append(metas, a.episodeMeta(cards[index], mode))
	}
	writeJSON(w, http.StatusOK, 900, map[string]any{"metas": metas})
	return true
}

// episodeManifestRows are the two combined rows for the home screen.
func (a *addon) episodeManifestRows() []map[string]any {
	if !a.episodeRowsEnabled() {
		return nil
	}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	return []map[string]any{
		{"type": "series", "id": newEpisodesRowID, "name": "Nye afsnit", "showInHome": true, "extra": extra},
		{"type": "series", "id": upcomingEpisodesRowID, "name": "Kommende afsnit", "showInHome": true, "extra": extra},
	}
}

// episodeRowServed reports whether a library's episode row is listed: only
// with TMDB configured and shows to ask about.
func (a *addon) episodeRowServed(id string) bool {
	if _, _, _, ok := a.episodeRow(id); !ok || id == newEpisodesRowID || id == upcomingEpisodesRowID {
		return false
	}
	return a.episodeRowsEnabled()
}
