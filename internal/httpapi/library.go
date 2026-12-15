package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

// listLibrary returns one server-side page of the library page: titles
// matching the search, kind, status and folder filters in the chosen order,
// together with the counts the page shows. The whole library never has to be
// sent to the browser.
func (server *Server) listLibrary(writer http.ResponseWriter, request *http.Request) {
	text := strings.TrimSpace(request.URL.Query().Get("q"))
	if len([]rune(text)) > 200 {
		writeError(writer, http.StatusBadRequest, "invalid_query", "the search text is too long")
		return
	}
	kind := catalog.MediaKind(strings.TrimSpace(request.URL.Query().Get("kind")))
	if kind != "" && kind != catalog.KindMovie && kind != catalog.KindSeries {
		writeError(writer, http.StatusBadRequest, "invalid_kind", "kind must be movie or series")
		return
	}
	status := strings.TrimSpace(request.URL.Query().Get("status"))
	if status != "" && status != "missing" && status != "attention" && status != "not_fetched" {
		writeError(writer, http.StatusBadRequest, "invalid_status", "status must be missing, attention or not_fetched")
		return
	}
	order := strings.TrimSpace(request.URL.Query().Get("sort"))
	if order == "" {
		order = "title"
	}
	if order != "title" && order != "added" && order != "year_desc" && order != "year_asc" {
		writeError(writer, http.StatusBadRequest, "invalid_sort", "sort must be title, added, year_desc or year_asc")
		return
	}
	var folder uuid.UUID
	if raw := strings.TrimSpace(request.URL.Query().Get("folder")); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeError(writer, http.StatusBadRequest, "invalid_id", "folder must be a library folder ID")
			return
		}
		folder = parsed
	}
	limit := 0
	if raw := strings.TrimSpace(request.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			writeError(writer, http.StatusBadRequest, "invalid_request", "limit must be a whole number from 1 to 200")
			return
		}
		limit = parsed
	}
	offset := 0
	if raw := strings.TrimSpace(request.URL.Query().Get("offset")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeError(writer, http.StatusBadRequest, "invalid_request", "offset must be a whole number from 0")
			return
		}
		offset = parsed
	}
	page, err := server.store.LibraryPage(request.Context(), postgres.LibraryQuery{
		Query: text, Kind: kind, Status: status, Folder: folder, Sort: order, Limit: limit, Offset: offset,
	})
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load the library")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: page})
}
