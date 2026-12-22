package stremio

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	playbackFamilyPopular    = "family_popular"
	familyPopularRowID       = "family-popular"
	familyPopularWindow      = 30 * 24 * time.Hour
	familyPopularLimit       = 40
	familyPopularMinTitles   = 5
	familyPopularCacheSecond = 60
)

// familyPopularTitle is one title in the playback-driven family popular row.
type familyPopularTitle struct {
	IMDb    string
	Kind    string
	Name    string
	Year    int
	Viewers int
	LastAt  time.Time
}

func playbackSessionTime(session PlaybackSession) time.Time {
	at := session.StartedAt
	if session.LastActivity.After(at) {
		at = session.LastActivity
	}
	if session.EndedAt != nil && session.EndedAt.After(at) {
		at = *session.EndedAt
	}
	return at
}

// familyPopularSession reports whether a playback session belongs to the
// profile the row is served on: kids profile viewers only for kids, and the
// rest of the household for the main profile.
func familyPopularSession(session PlaybackSession, kids bool) bool {
	profile := strings.ToLower(strings.TrimSpace(session.Profile))
	if kids {
		return profile == "kids" || profile == "teen"
	}
	return profile != "kids" && profile != "teen"
}

func familyPopularViewerKey(session PlaybackSession) string {
	if id := strings.TrimSpace(session.ViewerID); id != "" {
		return "id:" + id
	}
	if name := strings.ToLower(strings.TrimSpace(session.Viewer)); name != "" {
		return "name:" + name
	}
	return "shared"
}

// playbackFamilyRanked lists the profile's titles watched in the last 30
// days, most distinct viewers first and newest watched first among equals.
func (a *addon) playbackFamilyRanked() []familyPopularTitle {
	if a.playback == nil {
		return nil
	}
	_, history := a.playback.snapshot()
	now := time.Now()
	cutoff := now.Add(-familyPopularWindow)
	kids := a.cfg.KidsMode
	type tally struct {
		title   familyPopularTitle
		viewers map[string]struct{}
	}
	counts := map[string]*tally{}
	for _, session := range history {
		if !familyPopularSession(session, kids) {
			continue
		}
		if session.Kind != "movie" && session.Kind != "series" {
			continue
		}
		if !imdbIDPattern.MatchString(session.IMDb) {
			continue
		}
		at := playbackSessionTime(session)
		if at.IsZero() || at.Before(cutoff) {
			continue
		}
		t := counts[session.IMDb]
		if t == nil {
			t = &tally{title: familyPopularTitle{IMDb: session.IMDb, Kind: session.Kind}, viewers: map[string]struct{}{}}
			counts[session.IMDb] = t
		}
		t.viewers[familyPopularViewerKey(session)] = struct{}{}
		if t.title.LastAt.IsZero() || at.After(t.title.LastAt) {
			t.title.LastAt = at
			if session.Kind != "" {
				t.title.Kind = session.Kind
			}
			if title := strings.TrimSpace(session.Title); title != "" {
				t.title.Name = title
			}
			if session.Year > 0 {
				t.title.Year = session.Year
			}
		} else if t.title.Name == "" && strings.TrimSpace(session.Title) != "" {
			t.title.Name = strings.TrimSpace(session.Title)
		} else if t.title.Year == 0 && session.Year > 0 {
			t.title.Year = session.Year
		}
	}
	ranked := make([]familyPopularTitle, 0, len(counts))
	for _, t := range counts {
		t.title.Viewers = len(t.viewers)
		ranked = append(ranked, t.title)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Viewers != ranked[j].Viewers {
			return ranked[i].Viewers > ranked[j].Viewers
		}
		if !ranked[i].LastAt.Equal(ranked[j].LastAt) {
			return ranked[i].LastAt.After(ranked[j].LastAt)
		}
		return ranked[i].IMDb < ranked[j].IMDb
	})
	if len(ranked) > familyPopularLimit {
		ranked = ranked[:familyPopularLimit]
	}
	return ranked
}

func (a *addon) familyPopularDefs() []catalogDefinition {
	if a.cat() == nil {
		return nil
	}
	defs := []catalogDefinition{}
	for _, def := range a.cat().defs {
		if def.Playback == playbackFamilyPopular {
			defs = append(defs, def)
		}
	}
	return defs
}

// familyPopularManifestRows lists the playback-driven family row once in the
// manifest, with films and series together, when it has at least
// familyPopularMinTitles titles. Without a shelf of its own the row can only
// be listed per media type.
func (a *addon) familyPopularManifestRows() []map[string]any {
	ranked := a.playbackFamilyRanked()
	if len(ranked) < familyPopularMinTitles {
		return nil
	}
	kinds := map[string]bool{}
	for _, title := range ranked {
		kinds[title.Kind] = true
	}
	extra := []map[string]any{
		{"name": "skip", "isRequired": false},
		{"name": "genre", "isRequired": false},
	}
	rows := []map[string]any{}
	for _, def := range a.familyPopularDefs() {
		types := []string{def.manifestType()}
		if types[0] == def.Type {
			types = []string{"movie", "series"}
		}
		for _, kind := range types {
			if (kind == "movie" || kind == "series") && !kinds[kind] {
				continue
			}
			rows = append(rows, map[string]any{
				"type": kind, "id": def.ID, "name": def.manifestName(), "showInHome": def.showInHome(catalogNow()), "extra": extra,
			})
		}
	}
	return rows
}

// familyPopularRowServed reports whether a configured playback row should be
// listed in collections and the manifest.
func (a *addon) familyPopularRowServed(id string) bool {
	def, ok := a.cat().Lookup(id)
	if !ok || def.Playback != playbackFamilyPopular {
		return false
	}
	return len(a.playbackFamilyRanked()) >= familyPopularMinTitles
}

// familyPopularCatalog serves a configured playback-driven family row.
func (a *addon) familyPopularCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	def, ok := a.cat().Lookup(catalogID)
	if !ok || def.Playback != playbackFamilyPopular {
		return false
	}
	kindFilter := kind
	if kind != "movie" && kind != "series" {
		if !def.servesType(kind) {
			http.NotFound(w, r)
			return true
		}
		kindFilter = ""
	}
	limit := def.Limit
	if limit <= 0 || limit > familyPopularLimit {
		limit = familyPopularLimit
	}
	extra, _ := url.ParseQuery(extraRaw)
	genre := strings.TrimSpace(extra.Get("genre"))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := make([]map[string]any, 0, min(limit, catalogPageSize))
	ranked := a.playbackFamilyRanked()
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	for _, title := range ranked {
		if kindFilter != "" && title.Kind != kindFilter {
			continue
		}
		meta, genres := a.liveMetaCard(title.Kind, title.IMDb, title.Name, title.Year, nil)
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
		if kindFilter != "" {
			a.queueTitlePages(r.Context(), kindFilter, metas)
		} else {
			queued := 0
			for _, meta := range metas {
				id, _ := meta["id"].(string)
				itemKind, _ := meta["type"].(string)
				a.queueTitle(itemKind, id)
				if queued++; queued == 3 {
					break
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, familyPopularCacheSecond, map[string]any{"metas": metas})
	return true
}

// familyPopularSnapshotItems are the row's titles for Kataloger and the
// Katalogstudie preview, enriched from the current snapshot when available.
func (a *addon) familyPopularSnapshotItems(limit int) []catalogSnapshotItem {
	ranked := a.playbackFamilyRanked()
	if limit <= 0 || limit > familyPopularLimit {
		limit = familyPopularLimit
	}
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	snapshot := a.currentSnapshot()
	items := make([]catalogSnapshotItem, 0, len(ranked))
	for _, title := range ranked {
		item := catalogSnapshotItem{ID: title.IMDb, Type: title.Kind, Name: title.Name}
		if title.Year > 0 {
			item.ReleaseInfo = strconv.Itoa(title.Year)
		}
		if snapshot != nil {
			if found, ok := snapshot.Lookup(title.IMDb); ok {
				if found.Type == "" {
					found.Type = title.Kind
				}
				if found.Name == "" {
					found.Name = title.Name
				}
				if found.ReleaseInfo == "" {
					found.ReleaseInfo = item.ReleaseInfo
				}
				item = found
			}
		}
		if item.Poster == "" {
			item.Poster = "https://images.metahub.space/poster/medium/" + title.IMDb + "/img"
		}
		items = append(items, item)
	}
	return items
}

func (a *addon) familyPopularRowView(def catalogDefinition, summary bool) CatalogRowView {
	row := CatalogRowView{ID: def.ID, Name: def.ShortName, Library: def.Shelf, Titles: []CatalogTitle{}}
	items := a.familyPopularSnapshotItems(def.Limit)
	row.TitleCount = len(items)
	if !summary {
		row.Titles = make([]CatalogTitle, 0, len(items))
		for _, item := range items {
			row.Titles = append(row.Titles, CatalogTitle{item.Name, item.Poster, item.ReleaseInfo})
		}
	}
	return row
}
