package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

type stremioSettingsInput struct {
	SharedLinksEnabled *bool `json:"shared_links_enabled"`
}

func (server *Server) updateStremioSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioSettingsInput
	if err := decodeJSON(request, &input, 4<<10); err != nil || input.SharedLinksEnabled == nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must specify shared_links_enabled")
		return
	}
	if err := server.stremio.SetSharedLinksEnabled(*input.SharedLinksEnabled); err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_not_saved", "the Stremio settings could not be saved")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: server.stremioAddonSnapshot()})
}

type sharedHistoryCleared struct {
	Removed int `json:"removed"`
}

// sharedHistoryClearConfirmTimeout stays below the API server's 60-second
// WriteTimeout so an owner receives an explicit failure response even while a
// database outage is still being retried in the persistence queue.
var sharedHistoryClearConfirmTimeout = 45 * time.Second

func (server *Server) clearSharedPlaybackHistory(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), sharedHistoryClearConfirmTimeout)
	defer cancel()
	removed, err := server.stremio.ClearSharedPlaybackHistory(ctx)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(writer, http.StatusGatewayTimeout, "history_clear_unconfirmed", "the shared playback history deletion could not be confirmed before the deadline")
			return
		}
		if errors.Is(err, stremio.ErrPlaybackHistoryWriteUnconfirmed) {
			writeError(writer, http.StatusServiceUnavailable, "history_clear_unconfirmed", "the shared playback history deletion is pending retry")
			return
		}
		writeError(writer, http.StatusInternalServerError, "history_not_cleared", "the shared playback history could not be cleared")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: sharedHistoryCleared{Removed: removed}})
}
