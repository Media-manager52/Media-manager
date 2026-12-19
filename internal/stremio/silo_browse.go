package stremio

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	siloMoviesLibrary = "1"
	siloSeriesLibrary = "2"
	siloSectionLimit  = 24
)

func (s *siloServer) siloBrowseRoutes() {
	s.mux.HandleFunc("GET /api/v2/user/libraries", s.authed(s.handleUserLibraries))
	s.mux.HandleFunc("GET /api/v2/home/sections", s.authed(s.handleHomeSections))
	s.mux.HandleFunc("GET /api/v2/home/sections/{id}/items", s.authed(s.handleHomeSectionItems))
	s.mux.HandleFunc("GET /api/v2/home/layout", s.authed(s.handleHomeLayout))
	s.mux.HandleFunc("GET /api/v2/library/{id}/sections", s.authed(s.handleLibrarySections))
	s.mux.HandleFunc("GET /api/v2/library/{id}/sections/{section_id}/items", s.authed(s.handleLibrarySectionItems))
	s.mux.HandleFunc("GET /api/v2/library/{id}/layout", s.authed(s.handleLibraryLayout))
	s.mux.HandleFunc("GET /api/v2/catalog", s.authed(s.handleCatalogGet))
	s.mux.HandleFunc("POST /api/v2/catalog/query", s.authed(s.handleCatalogQuery))
	s.mux.HandleFunc("GET /api/v2/catalog/items/{id}", s.authed(s.handleCatalogItem))
	s.mux.HandleFunc("GET /api/v2/catalog/items/{id}/versions", s.authed(s.handleCatalogItemVersions))
	s.mux.HandleFunc("GET /api/v2/catalog/items/{id}/episodes", s.authed(s.handleCatalogItemEpisodes))
	s.mux.HandleFunc("GET /api/v2/catalog/series/{id}/seasons", s.authed(s.handleSeriesSeasons))
	s.mux.HandleFunc("GET /api/v2/catalog/series/{id}/seasons/{num}/episodes", s.authed(s.handleSeriesSeasonEpisodes))
	s.mux.HandleFunc("GET /api/v2/watch/{id}", s.authed(s.handleWatch))
	s.mux.HandleFunc("GET /api/v2/watch/{id}/trickplay", s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
		siloProblem(w, http.StatusNotImplemented, "capability_unsupported", "Trickplay is not available.")
	}))
	s.mux.HandleFunc("GET /api/v2/markers/items/{id}", s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
		writeSiloJSON(w, http.StatusOK, map[string]any{"marker_segments": []any{}})
	}))
	s.mux.HandleFunc("GET /api/v2/markers/files/{id}", s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
		writeSiloJSON(w, http.StatusOK, map[string]any{"marker_segments": []any{}})
	}))
	s.mux.HandleFunc("GET /api/v2/catalog/items/{id}/collections", s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
		writeSiloJSON(w, http.StatusOK, map[string]any{"items": []any{}})
	}))
	s.mux.HandleFunc("GET /api/v2/calendar", s.authed(func(w http.ResponseWriter, _ *http.Request, _ Viewer) {
		writeSiloJSON(w, http.StatusOK, map[string]any{"items": []any{}})
	}))
}

func siloLibraryKind(id string) (string, bool) {
	switch strings.TrimSpace(id) {
	case siloMoviesLibrary:
		return "movie", true
	case siloSeriesLibrary:
		return "series", true
	}
	return "", false
}

func siloLibraryInfo(kind string) (id, name, kindType string) {
	if kind == "series" {
		return siloSeriesLibrary, "Serier", "shows"
	}
	return siloMoviesLibrary, "Film", "movies"
}

// mediaItems lists the viewer's playable library titles of one kind. The kids
// addon filters by its snapshot so children only see allowed titles.
func (s *siloServer) mediaItems(ctx context.Context, a *addon, kind string) []mediaItem {
	library, err := a.mm.Library(ctx)
	if err != nil || library == nil {
		return nil
	}
	items := make([]mediaItem, 0)
	for _, item := range library.items {
		if item.Kind != kind {
			continue
		}
		imdb := item.identity("imdb")
		if imdb == "" || item.PlayableFiles <= 0 {
			continue
		}
		if a.cfg.KidsMode && !a.kidsAllowed(target{Kind: kind, IMDb: imdb}) {
			continue
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].CreatedAt.After(items[j].CreatedAt) })
	return items
}

func (s *siloServer) allLibraryItems(ctx context.Context, a *addon, libraryID, mediaType, query string) []mediaItem {
	kinds := []string{"movie", "series"}
	if kind, ok := siloLibraryKind(libraryID); ok {
		kinds = []string{kind}
	}
	if mediaType == "movie" || mediaType == "series" {
		kinds = []string{mediaType}
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	out := []mediaItem{}
	seen := map[string]bool{}
	for _, kind := range kinds {
		for _, item := range s.mediaItems(ctx, a, kind) {
			imdb := item.identity("imdb")
			if seen[kind+":"+imdb] {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(item.Title), needle) {
				continue
			}
			seen[kind+":"+imdb] = true
			out = append(out, item)
		}
	}
	return out
}

func (s *siloServer) handleUserLibraries(w http.ResponseWriter, _ *http.Request, v Viewer) {
	items := []any{}
	for _, kind := range []string{"movie", "series"} {
		id, name, kindType := siloLibraryInfo(kind)
		items = append(items, map[string]any{
			"id": id, "name": name, "type": kindType, "sort_order": len(items),
			"box_sets_enabled": false,
		})
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *siloServer) handleHomeSections(w http.ResponseWriter, r *http.Request, v Viewer) {
	writeSiloJSON(w, http.StatusOK, map[string]any{"sections": s.homeSections(r.Context(), v, true)})
}

func (s *siloServer) handleHomeSectionItems(w http.ResponseWriter, r *http.Request, v Viewer) {
	id := r.PathValue("id")
	for _, section := range s.homeSections(r.Context(), v, true) {
		sec := section.(map[string]any)
		if sec["id"] == id {
			writeSiloJSON(w, http.StatusOK, sec)
			return
		}
	}
	siloProblem(w, http.StatusNotFound, "not_found", "Section not found.")
}

func (s *siloServer) handleHomeLayout(w http.ResponseWriter, r *http.Request, v Viewer) {
	sections := s.homeSections(r.Context(), v, false)
	layout := make([]map[string]any, 0, len(sections))
	for _, raw := range sections {
		sec := raw.(map[string]any)
		layout = append(layout, map[string]any{
			"id": sec["id"], "section_type": sec["section_type"], "title": sec["title"],
			"featured": false, "item_limit": siloSectionLimit, "is_custom": false, "customized": false,
		})
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"sections": layout, "included_sections": []any{}})
}

func (s *siloServer) homeSections(ctx context.Context, v Viewer, withItems bool) []any {
	a := s.addonFor(v)
	if a == nil {
		return []any{}
	}
	sections := []any{}
	if cards := s.continueWatchingCards(v); len(cards) > 0 {
		sections = append(sections, map[string]any{
			"id": "continue_watching", "section_type": "continue_watching", "title": "Fortsæt",
			"featured": false, "item_limit": 20, "total_count": len(cards),
			"is_custom": false, "customized": false, "items": cards,
		})
	}
	for _, kind := range []string{"movie", "series"} {
		id, name, _ := siloLibraryInfo(kind)
		items := s.mediaItems(ctx, a, kind)
		cards := make([]any, 0, len(items))
		for i, item := range items {
			if i >= siloSectionLimit {
				break
			}
			cards = append(cards, siloCardForItem(a, item))
		}
		sectionID := "latest-" + id
		sec := map[string]any{
			"id": sectionID, "section_type": "recently_added", "title": "Senest tilføjet i " + name,
			"featured": false, "item_limit": siloSectionLimit, "total_count": len(items),
			"is_custom": false, "customized": false, "items": []any{},
		}
		if withItems {
			sec["items"] = cards
		}
		if len(cards) > 0 {
			sections = append(sections, sec)
		}
	}
	curated := siloHomeSectionRows(a, time.Now())
	if len(curated) > 10 {
		curated = curated[:10]
	}
	for _, row := range curated {
		sections = append(sections, row)
	}
	for _, raw := range sections {
		sec, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		items, ok := sec["items"].([]any)
		if !ok {
			continue
		}
		for _, cardRaw := range items {
			if card, ok := cardRaw.(map[string]any); ok {
				s.applyCardState(v, card)
			}
		}
	}
	return sections
}

func (s *siloServer) handleLibrarySections(w http.ResponseWriter, r *http.Request, v Viewer) {
	kind, ok := siloLibraryKind(r.PathValue("id"))
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "Library not found.")
		return
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"sections": s.librarySections(r.Context(), v, kind, true)})
}

func (s *siloServer) handleLibraryLayout(w http.ResponseWriter, r *http.Request, v Viewer) {
	kind, ok := siloLibraryKind(r.PathValue("id"))
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "Library not found.")
		return
	}
	sections := s.librarySections(r.Context(), v, kind, false)
	layout := make([]map[string]any, 0, len(sections))
	for _, raw := range sections {
		sec := raw.(map[string]any)
		layout = append(layout, map[string]any{
			"id": sec["id"], "section_type": sec["section_type"], "title": sec["title"],
			"featured": false, "item_limit": siloSectionLimit, "is_custom": false, "customized": false,
		})
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"sections": layout, "included_sections": []any{}})
}

func (s *siloServer) handleLibrarySectionItems(w http.ResponseWriter, r *http.Request, v Viewer) {
	kind, ok := siloLibraryKind(r.PathValue("id"))
	if !ok {
		siloProblem(w, http.StatusNotFound, "not_found", "Library not found.")
		return
	}
	id := r.PathValue("section_id")
	for _, raw := range s.librarySections(r.Context(), v, kind, true) {
		sec := raw.(map[string]any)
		if sec["id"] == id {
			writeSiloJSON(w, http.StatusOK, sec)
			return
		}
	}
	siloProblem(w, http.StatusNotFound, "not_found", "Section not found.")
}

func (s *siloServer) librarySections(ctx context.Context, v Viewer, kind string, withItems bool) []any {
	a := s.addonFor(v)
	if a == nil {
		return []any{}
	}
	id, name, _ := siloLibraryInfo(kind)
	items := s.mediaItems(ctx, a, kind)
	cards := make([]any, 0, len(items))
	for i, item := range items {
		if i >= siloSectionLimit {
			break
		}
		cards = append(cards, siloCardForItem(a, item))
	}
	for _, raw := range cards {
		if card, ok := raw.(map[string]any); ok {
			s.applyCardState(v, card)
		}
	}
	sec := map[string]any{
		"id": "latest-" + id, "section_type": "recently_added", "title": "Senest tilføjet i " + name,
		"featured": false, "item_limit": siloSectionLimit, "total_count": len(items),
		"is_custom": false, "customized": false, "library_id": id, "items": []any{},
	}
	if withItems {
		sec["items"] = cards
	}
	return []any{sec}
}

func (s *siloServer) handleCatalogGet(w http.ResponseWriter, r *http.Request, v Viewer) {
	q := r.URL.Query()
	s.siloCatalog(w, r, v, siloCatalogRequest{
		LibraryID: q.Get("library_id"), MediaType: q.Get("type"), Query: q.Get("q"), Genre: q.Get("genre"),
		Limit: siloIntParam(q.Get("limit")), Cursor: q.Get("cursor"), Sort: q.Get("sort"),
		Source: q.Get("source"), SectionID: q.Get("section_id"),
	})
}

func (s *siloServer) handleCatalogQuery(w http.ResponseWriter, r *http.Request, v Viewer) {
	var body map[string]any
	if !decodeJSONBody(w, r, &body) {
		return
	}
	s.siloCatalog(w, r, v, siloCatalogRequest{
		LibraryID: siloString(body["library_id"]), MediaType: siloString(body["type"]),
		Query: siloString(body["q"]), Genre: siloString(body["genre"]), Limit: siloInt(body["limit"]),
		Cursor: siloString(body["cursor"]), Sort: siloString(body["sort"]),
		Source: siloString(body["source"]), SectionID: siloString(body["section_id"]),
	})
}

type siloCatalogRequest struct {
	LibraryID, MediaType, Query, Genre, Cursor, Sort, Source, SectionID string
	Limit                                                               int
}

func siloIntParam(value string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(value))
	return n
}

func (s *siloServer) siloCatalog(w http.ResponseWriter, r *http.Request, v Viewer, req siloCatalogRequest) {
	a := s.addonFor(v)
	if a == nil {
		siloProblem(w, http.StatusNotFound, "not_found", "Catalog not found.")
		return
	}
	limit := req.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	libraryID := req.LibraryID
	if req.Source == "section" && strings.HasPrefix(req.SectionID, "latest-") {
		libraryID = strings.TrimPrefix(req.SectionID, "latest-")
	}
	items := s.allLibraryItems(r.Context(), a, libraryID, req.MediaType, req.Query)
	if req.Genre != "" {
		filtered := items[:0]
		for _, item := range items {
			if item.Metadata == nil {
				continue
			}
			for _, g := range item.Metadata.Genres {
				if strings.EqualFold(g, req.Genre) {
					filtered = append(filtered, item)
					break
				}
			}
		}
		items = filtered
	}
	var all []map[string]any
	switch {
	case req.Source == "section" && strings.HasPrefix(req.SectionID, "cat-"):
		all, _ = s.siloCuratedSectionCards(a, req.SectionID)
	case req.Query != "":
		all = s.siloSearchCards(r.Context(), a, req.Query, libraryID, req.MediaType)
	default:
		switch {
		case strings.HasPrefix(req.Sort, "-title"):
			sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Title) > strings.ToLower(items[j].Title) })
		case strings.HasPrefix(req.Sort, "title"):
			sort.SliceStable(items, func(i, j int) bool { return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title) })
		case strings.HasPrefix(req.Sort, "year"):
			sort.SliceStable(items, func(i, j int) bool { return items[i].Year < items[j].Year })
		case strings.HasPrefix(req.Sort, "-year"):
			sort.SliceStable(items, func(i, j int) bool { return items[i].Year > items[j].Year })
		}
		all = make([]map[string]any, 0, len(items))
		for _, item := range items {
			all = append(all, siloCardForItem(a, item))
		}
	}
	if req.Genre != "" && len(all) > 0 && (req.Source == "section" || req.Query != "") {
		filtered := all[:0]
		for _, card := range all {
			for _, g := range siloStrings(card["genres"]) {
				if strings.EqualFold(g, req.Genre) {
					filtered = append(filtered, card)
					break
				}
			}
		}
		all = filtered
	}
	for _, card := range all {
		s.applyCardState(v, card)
	}
	total := len(all)
	offset := siloIntParam(req.Cursor)
	if offset < 0 || offset > total {
		offset = 0
	}
	end := offset + limit
	hasMore := end < total
	if end > total {
		end = total
	}
	cards := make([]any, 0, end-offset)
	for i := offset; i < end; i++ {
		cards = append(cards, all[i])
	}
	var nextCursor any = nil
	if hasMore {
		nextCursor = strconv.Itoa(end)
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{
		"window_cursor": "", "total": total, "total_exact": true, "items": cards,
		"page": map[string]any{"has_more": hasMore, "next_cursor": nextCursor},
	})
}
