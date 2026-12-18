package httpapi

import (
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

// archiveMedia retires a confirmed unwanted media record (for example test or
// acceptance residue) from the active catalog. It cancels the media's
// non-terminal workflows and soft-deletes the media row, but never deletes a
// file, AltMount source, or durable history. It refuses when the media has
// current published files or in-flight work, so legitimate media is protected.
func (server *Server) archiveMedia(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	result, err := server.store.ArchiveMedia(request.Context(), id, time.Now().UTC())
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	case errors.Is(err, postgres.ErrMediaHasPublishedFiles):
		writeError(writer, http.StatusConflict, "archive_refused", "media has current published files; resolve the publication before archiving")
		return
	case errors.Is(err, postgres.ErrMediaHasInFlightWork):
		writeError(writer, http.StatusConflict, "archive_refused", "media has in-flight work that cannot be archived safely")
		return
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "database_error", "media could not be archived")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
}

// unarchiveMedia returns archived media to the active catalog. Workflows the
// archive cancelled stay cancelled; acquisition starts again only when asked.
func (server *Server) unarchiveMedia(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	result, err := server.store.UnarchiveMedia(request.Context(), id, time.Now().UTC())
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	case errors.Is(err, postgres.ErrMediaInRecycleBin):
		writeError(writer, http.StatusConflict, "unarchive_refused", "media is in the recycle bin; restore it from there")
		return
	case errors.Is(err, postgres.ErrConcurrentModification):
		writeError(writer, http.StatusConflict, "concurrent_modification", "media changed while it was being restored; try again")
		return
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "database_error", "media could not be restored")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
}

func (server *Server) recycleMedia(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	if request.URL.Query().Get("cancel_open_work") == "true" {
		if _, err := server.store.CancelOpenWorkOfMedia(request.Context(), id, time.Now().UTC()); err != nil {
			writeConflict(writer, err, "recycle_failed", err.Error())
			return
		}
	}
	entries, err := server.store.PlanMediaRecycle(request.Context(), id, time.Now().UTC())
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "media was not found")
		return
	}
	var refusal postgres.ActionRefusal
	if errors.As(err, &refusal) {
		writeErrorHint(writer, http.StatusConflict, refusal.Code, refusal.Message, refusal.Hint)
		return
	}
	if err != nil {
		writeError(writer, http.StatusConflict, "recycle_failed", err.Error())
		return
	}
	writeJSON(writer, http.StatusAccepted, dataEnvelope{Data: entries})
}

func (server *Server) relocateMedia(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "media")
	if !ok {
		return
	}
	var input relocateMediaInput
	if err := decodeJSON(request, &input, 8<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "request body is invalid")
		return
	}
	rootID, parseErr := uuid.Parse(input.RootID)
	if input.RootID == "" || parseErr != nil {
		writeError(writer, http.StatusBadRequest, "invalid_root", "root_id must be a library root ID")
		return
	}
	result, err := server.store.RelocateMedia(request.Context(), id, rootID, time.Now().UTC())
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "media or root was not found")
		return
	}
	if err != nil {
		writeConflict(writer, err, "relocate_failed", err.Error())
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
}
