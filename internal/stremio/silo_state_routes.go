package stremio

import (
	"net/http"
	"sort"
	"strings"
)

func (s *siloServer) siloStateRoutes() {
	s.mux.HandleFunc("GET /api/v2/favorites", s.authed(s.handleListMembers("favorites")))
	s.mux.HandleFunc("GET /api/v2/favorites/{item_id}", s.authed(s.handleGetMember("favorites")))
	s.mux.HandleFunc("GET /api/v2/favorites/{item_id}/membership", s.authed(s.handleMembership("favorites")))
	s.mux.HandleFunc("PUT /api/v2/favorites/{item_id}", s.authed(s.handleSetMember("favorites", true)))
	s.mux.HandleFunc("DELETE /api/v2/favorites/{item_id}", s.authed(s.handleSetMember("favorites", false)))
	s.mux.HandleFunc("GET /api/v2/watchlist", s.authed(s.handleListMembers("watchlist")))
	s.mux.HandleFunc("GET /api/v2/watchlist/{item_id}", s.authed(s.handleGetMember("watchlist")))
	s.mux.HandleFunc("GET /api/v2/watchlist/{item_id}/membership", s.authed(s.handleMembership("watchlist")))
	s.mux.HandleFunc("PUT /api/v2/watchlist/{item_id}", s.authed(s.handleSetMember("watchlist", true)))
	s.mux.HandleFunc("DELETE /api/v2/watchlist/{item_id}", s.authed(s.handleSetMember("watchlist", false)))
	s.mux.HandleFunc("POST /api/v2/watched/{id}", s.authed(s.handleWatched(true)))
	s.mux.HandleFunc("DELETE /api/v2/watched/{id}", s.authed(s.handleWatched(false)))
	s.mux.HandleFunc("GET /api/v2/progress", s.authed(s.handleProgressList))
	s.mux.HandleFunc("DELETE /api/v2/progress/{id}/position", s.authed(s.handleClearProgress))
	s.mux.HandleFunc("GET /api/v2/history", s.authed(s.handleHistory))
}

func (s *siloServer) handleListMembers(list string) func(http.ResponseWriter, *http.Request, Viewer) {
	return func(w http.ResponseWriter, r *http.Request, v Viewer) {
		a := s.addonFor(v)
		members := s.members(list, siloViewerKey(v))
		type row struct {
			id string
			at string
		}
		rows := make([]row, 0, len(members))
		for id, at := range members {
			if a != nil && a.cfg.KidsMode && !s.siloContentAllowed(r.Context(), a, v, id) {
				continue
			}
			rows = append(rows, row{id: id, at: at})
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].at > rows[j].at })
		items := []any{}
		for _, r := range rows {
			card := s.cardByID(r.id)
			if card == nil {
				card = siloPlaceholderCard(r.id)
			}
			items = append(items, s.applyCardState(v, card))
		}
		writeSiloJSON(w, http.StatusOK, map[string]any{"items": items})
	}
}

func siloPlaceholderCard(itemID string) map[string]any {
	kind := "movie"
	if strings.HasPrefix(itemID, "episode:") || strings.HasPrefix(itemID, "series:") {
		kind = "series"
	}
	return map[string]any{"content_id": itemID, "type": kind, "title": itemID, "status": "matched", "genres": []string{}}
}

func (s *siloServer) handleGetMember(list string) func(http.ResponseWriter, *http.Request, Viewer) {
	return func(w http.ResponseWriter, r *http.Request, v Viewer) {
		id := r.PathValue("item_id")
		if a := s.addonFor(v); a != nil && a.cfg.KidsMode && !s.siloContentAllowed(r.Context(), a, v, id) {
			siloProblem(w, http.StatusNotFound, "not_found", "The item is not on this list.")
			return
		}
		at, ok := s.member(list, siloViewerKey(v), id)
		if !ok {
			siloProblem(w, http.StatusNotFound, "not_found", "The item is not on this list.")
			return
		}
		writeSiloJSON(w, http.StatusOK, map[string]any{"item_id": id, "added_at": at})
	}
}

func (s *siloServer) handleMembership(list string) func(http.ResponseWriter, *http.Request, Viewer) {
	return func(w http.ResponseWriter, r *http.Request, v Viewer) {
		id := r.PathValue("item_id")
		if a := s.addonFor(v); a != nil && a.cfg.KidsMode && !s.siloContentAllowed(r.Context(), a, v, id) {
			writeSiloJSON(w, http.StatusOK, map[string]any{"item_id": id, "is_member": false})
			return
		}
		at, ok := s.member(list, siloViewerKey(v), id)
		resp := map[string]any{"item_id": id, "is_member": ok}
		if ok {
			resp["added_at"] = at
		}
		writeSiloJSON(w, http.StatusOK, resp)
	}
}

func (s *siloServer) handleSetMember(list string, add bool) func(http.ResponseWriter, *http.Request, Viewer) {
	return func(w http.ResponseWriter, r *http.Request, v Viewer) {
		id := r.PathValue("item_id")
		if add {
			ref, ok := parseSiloContentID(id)
			if !ok {
				siloProblem(w, http.StatusBadRequest, "invalid_request", "Item id is invalid.")
				return
			}
			a := s.addonFor(v)
			if a == nil {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
			if _, allowed := s.siloTitleAllowed(r.Context(), a, v, ref.Kind, ref.IMDb); !allowed {
				siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
				return
			}
		}
		s.setMember(list, siloViewerKey(v), id, add)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *siloServer) handleWatched(played bool) func(http.ResponseWriter, *http.Request, Viewer) {
	return func(w http.ResponseWriter, r *http.Request, v Viewer) {
		id := r.PathValue("id")
		ref, ok := parseSiloContentID(id)
		if !ok {
			siloProblem(w, http.StatusBadRequest, "invalid_request", "Item id is invalid.")
			return
		}
		a := s.addonFor(v)
		if a == nil {
			siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
			return
		}
		if _, allowed := s.siloTitleAllowed(r.Context(), a, v, ref.Kind, ref.IMDb); !allowed {
			siloProblem(w, http.StatusNotFound, "not_found", "Item not found.")
			return
		}
		s.setProgress(siloViewerKey(v), id, 0, 0, &played)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *siloServer) handleProgressList(w http.ResponseWriter, r *http.Request, v Viewer) {
	key := siloViewerKey(v)
	a := s.addonFor(v)
	type row struct {
		id    string
		entry siloProgressEntry
	}
	var rows []row
	if s.state != nil {
		s.state.mu.Lock()
		func() {
			defer s.state.mu.Unlock()
			for id, e := range s.state.Data.Progress[key] {
				if e == nil {
					continue
				}
				rows = append(rows, row{id: id, entry: *e})
			}
		}()
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].entry.UpdatedAt > rows[j].entry.UpdatedAt
	})
	items := []any{}
	for _, row := range rows {
		if a != nil && a.cfg.KidsMode && !s.siloContentAllowed(r.Context(), a, v, row.id) {
			continue
		}
		items = append(items, map[string]any{
			"media_item_id": row.id, "position_seconds": row.entry.Position, "duration_seconds": row.entry.Duration,
			"completed": row.entry.Played, "updated_at": row.entry.UpdatedAt,
		})
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *siloServer) handleClearProgress(w http.ResponseWriter, r *http.Request, v Viewer) {
	id := r.PathValue("id")
	key := siloViewerKey(v)
	if s.state != nil {
		s.state.mu.Lock()
		defer s.state.mu.Unlock()
		if byViewer := s.state.Data.Progress[key]; byViewer != nil {
			delete(byViewer, id)
		}
		s.state.saveLocked()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *siloServer) handleHistory(w http.ResponseWriter, r *http.Request, v Viewer) {
	key := siloViewerKey(v)
	a := s.addonFor(v)
	type row struct {
		id    string
		entry siloProgressEntry
	}
	var rows []row
	if s.state != nil {
		s.state.mu.Lock()
		func() {
			defer s.state.mu.Unlock()
			for id, e := range s.state.Data.Progress[key] {
				if e != nil && e.Played {
					rows = append(rows, row{id: id, entry: *e})
				}
			}
		}()
	}
	items := []any{}
	for _, row := range rows {
		if a != nil && a.cfg.KidsMode && !s.siloContentAllowed(r.Context(), a, v, row.id) {
			continue
		}
		items = append(items, map[string]any{
			"media_item_id": row.id, "position_seconds": 0, "duration_seconds": row.entry.Duration,
			"completed": true, "updated_at": row.entry.UpdatedAt,
		})
	}
	writeSiloJSON(w, http.StatusOK, map[string]any{"items": items})
}
