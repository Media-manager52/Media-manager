package httpapi

import (
	"errors"
	"net/http"

	"github.com/media-manager/media-manager/internal/stremio"
)

type nuvioSyncInput struct {
	// Mode is "check" (show what would change) or "apply" (update the profiles).
	Mode string `json:"mode"`
}

func (server *Server) nuvioSyncStatus(writer http.ResponseWriter, _ *http.Request) {
	status := stremio.NuvioSyncStatus{}
	if server.stremio != nil {
		status = server.stremio.NuvioSync()
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: status})
}

func (server *Server) requestNuvioSync(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input nuvioSyncInput
	if err := decodeJSON(request, &input, 1<<10); err != nil || (input.Mode != "check" && input.Mode != "apply") {
		writeError(writer, http.StatusBadRequest, "invalid_mode", "mode must be check or apply")
		return
	}
	order, err := server.stremio.RequestNuvioSync(input.Mode)
	switch {
	case errors.Is(err, stremio.ErrBridgeMissing):
		writeError(writer, http.StatusConflict, "bridge_missing", err.Error())
	case errors.Is(err, stremio.ErrBridgeBusy):
		writeError(writer, http.StatusConflict, "bridge_busy", err.Error())
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "bridge_failed", "the request could not be written")
	default:
		writeJSON(writer, http.StatusAccepted, dataEnvelope{Data: order})
	}
}
