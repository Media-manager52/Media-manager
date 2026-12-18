package httpapi

import (
	"errors"
	"net/http"

	"github.com/media-manager/media-manager/internal/stremio"
)

func (server *Server) rotateStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	viewer, err := server.stremio.RotateViewer(request.PathValue("name"))
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the new address could not be saved")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewer})
	}
}
