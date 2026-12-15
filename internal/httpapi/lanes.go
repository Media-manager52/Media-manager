package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/settings"
)

type lanePauseInput struct {
	Paused *bool `json:"paused"`
}

func (server *Server) listBackgroundLanes(writer http.ResponseWriter, request *http.Request) {
	lanes, err := settings.Lanes(request.Context(), server.store)
	if err != nil {
		writeDatabaseError(writer, err, "could not load background lanes")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: lanes})
}

func (server *Server) setBackgroundLane(writer http.ResponseWriter, request *http.Request) {
	var input lanePauseInput
	if err := decodeJSON(request, &input, 1<<10); err != nil || input.Paused == nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "provide paused true or false")
		return
	}
	id := strings.TrimSpace(request.PathValue("lane"))
	err := settings.SetLanePaused(request.Context(), server.store, id, *input.Paused, time.Now())
	switch {
	case errors.Is(err, settings.ErrLaneProtected):
		writeError(writer, http.StatusConflict, "lane_protected", "backup, notification and cleanup lanes can never be paused")
		return
	case errors.Is(err, settings.ErrLaneUnknown):
		writeError(writer, http.StatusNotFound, "not_found", "unknown background lane")
		return
	case err != nil:
		writeDatabaseError(writer, err, "could not save the background lane setting")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: settings.Lane{ID: id, Pausable: true, Paused: *input.Paused}})
}
