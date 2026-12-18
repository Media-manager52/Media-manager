package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) getMediaDetail(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	detail, err := server.store.MediaDetail(request.Context(), id)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load media detail")
		return
	}
	// The title page acts on these workflows, so each carries its available
	// actions like GET /api/v1/workflows does.
	views := make([]workflowView, 0, len(detail.Workflows))
	for _, workflow := range detail.Workflows {
		views = append(views, newWorkflowView(workflow))
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: struct {
		postgres.MediaDetail
		Workflows []workflowView `json:"workflows"`
	}{MediaDetail: detail, Workflows: views}})
}

func (server *Server) getMedia(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	item, err := server.store.GetMedia(request.Context(), id)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load media")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: item})
}

func (server *Server) listMedia(writer http.ResponseWriter, request *http.Request) {
	if imdb := strings.ToLower(strings.TrimSpace(request.URL.Query().Get("imdb_id"))); imdb != "" {
		kind := catalog.MediaKind(request.URL.Query().Get("kind"))
		identities := []catalog.ExternalIdentity{{Namespace: "imdb", Value: imdb, State: catalog.IdentityVerified}}
		if kind != catalog.KindMovie && kind != catalog.KindSeries || catalog.ValidateIdentities(kind, identities) != nil {
			writeError(writer, http.StatusBadRequest, "invalid_identity", "provide kind movie or series and a valid IMDb ID")
			return
		}
		id, found, archived, err := server.store.MediaIDByIdentities(request.Context(), kind, identities)
		items := []catalog.MediaItem{}
		if err == nil && found && !archived {
			var item catalog.MediaItem
			item, err = server.store.GetMedia(request.Context(), id)
			if err == nil {
				items = append(items, item)
			}
		}
		if err != nil {
			writeError(writer, http.StatusInternalServerError, "database_error", "could not look up media")
			return
		}
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"count": len(items)}})
		return
	}
	rawTMDB := strings.TrimSpace(request.URL.Query().Get("tmdb_ids"))
	rawIMDB := strings.TrimSpace(request.URL.Query().Get("imdb_ids"))
	if rawTMDB != "" || rawIMDB != "" {
		tmdbIDs, message := parseTMDBIDs(rawTMDB)
		if message != "" {
			writeError(writer, http.StatusBadRequest, "invalid_identity", message)
			return
		}
		imdbIDs, message := parseIMDbIDs(rawIMDB)
		if message != "" {
			writeError(writer, http.StatusBadRequest, "invalid_identity", message)
			return
		}
		items, err := server.store.ListMediaByIdentities(request.Context(), tmdbIDs, imdbIDs)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, "database_error", "could not look up media")
			return
		}
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"count": len(items)}})
		return
	}
	limit, _ := strconv.Atoi(request.URL.Query().Get("limit"))
	if query := strings.TrimSpace(request.URL.Query().Get("q")); query != "" {
		if len([]rune(query)) > 200 {
			writeError(writer, http.StatusBadRequest, "invalid_query", "the search text is too long")
			return
		}
		kind := catalog.MediaKind(strings.TrimSpace(request.URL.Query().Get("kind")))
		if kind != "" && kind != catalog.KindMovie && kind != catalog.KindSeries {
			writeError(writer, http.StatusBadRequest, "invalid_kind", "kind must be movie or series")
			return
		}
		items, err := server.store.SearchMediaKind(request.Context(), query, kind, limit)
		if err != nil {
			writeError(writer, http.StatusInternalServerError, "database_error", "could not search the library")
			return
		}
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"count": len(items)}})
		return
	}
	offset, _ := strconv.Atoi(request.URL.Query().Get("offset"))
	items, err := server.store.ListMedia(request.Context(), limit, offset)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load media")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"limit": limit, "offset": offset, "count": len(items)}})
}

func (server *Server) listMediaStatus(writer http.ResponseWriter, request *http.Request) {
	items, err := server.store.MediaStatuses(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load the library status")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: items})
}

func (server *Server) listLibraryGaps(writer http.ResponseWriter, request *http.Request) {
	gaps, err := server.store.LibraryGaps(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load what the library is missing")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: gaps})
}

func (server *Server) listRecentAdditions(writer http.ResponseWriter, request *http.Request) {
	limit := 0
	if value := request.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 50 {
			writeError(writer, http.StatusBadRequest, "invalid_request", "limit must be a whole number from 1 to 50")
			return
		}
		limit = parsed
	}
	items, err := server.store.RecentAdditions(request.Context(), limit)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load recent additions")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"count": len(items)}})
}
