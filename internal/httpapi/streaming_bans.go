package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/media-manager/media-manager/internal/stremio"
)

type releaseBanInput struct {
	// Release is the exact release name, for example from a problem report.
	Release string `json:"release"`
	// Reason is shown in the list of bans (at most 200 characters).
	Reason string `json:"reason,omitempty"`
}

func (server *Server) listReleaseBans(writer http.ResponseWriter, request *http.Request) {
	if server.stremio == nil {
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: []stremio.ReleaseBan{}})
		return
	}
	bans, err := server.stremio.ReleaseBans(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "bans_unavailable", "the banned releases could not be read")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: bans})
}

func (server *Server) banRelease(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input releaseBanInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || strings.TrimSpace(input.Release) == "" || len(input.Release) > 500 {
		writeError(writer, http.StatusBadRequest, "invalid_release", "release must be a release name of at most 500 characters")
		return
	}
	ban, err := server.stremio.BanRelease(request.Context(), input.Release, input.Reason)
	switch {
	case errors.Is(err, stremio.ErrBansUnavailable):
		writeError(writer, http.StatusConflict, "bans_unavailable", err.Error())
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "ban_not_saved", "the ban could not be saved")
	default:
		writeJSON(writer, http.StatusCreated, dataEnvelope{Data: ban})
	}
}

func (server *Server) unbanRelease(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	if err := server.stremio.UnbanRelease(request.Context(), request.PathValue("key")); err != nil {
		writeError(writer, http.StatusInternalServerError, "ban_not_saved", "the ban could not be removed")
		return
	}
	writer.WriteHeader(http.StatusNoContent)
}
