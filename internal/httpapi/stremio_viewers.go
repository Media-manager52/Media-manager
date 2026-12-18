package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

func (server *Server) listStremioViewers(writer http.ResponseWriter, _ *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	viewers := server.stremio.Viewers()
	if viewers == nil {
		viewers = []stremio.ViewerLink{}
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewers})
}

func (server *Server) createStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioViewerInput
	if err := decodeJSON(request, &input, 4<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be one viewer")
		return
	}
	end, ok := guestPassEnd(input.ExpiresInHours, time.Now())
	if !ok {
		writeError(writer, http.StatusBadRequest, "invalid_expiry", "expires_in_hours must be between 0 (no end) and 8760")
		return
	}
	var expiresAt *time.Time
	if !end.IsZero() {
		expiresAt = &end
	}
	viewer, err := server.stremio.AddViewer(input.Name, input.Profile, expiresAt)
	switch {
	case errors.Is(err, stremio.ErrViewerExists):
		writeError(writer, http.StatusConflict, "viewer_exists", "a viewer with that name already exists")
	case errors.Is(err, stremio.ErrViewerInvalid):
		writeError(writer, http.StatusBadRequest, "invalid_viewer", "a viewer needs a name of 1-40 characters and a profile the addon has (main, or teen/kids when the kids profile is on)")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be saved")
	default:
		writeJSON(writer, http.StatusCreated, dataEnvelope{Data: viewer})
	}
}

func (server *Server) deleteStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	err := server.stremio.RemoveViewer(request.PathValue("name"))
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be removed")
	default:
		writer.WriteHeader(http.StatusNoContent)
	}
}

type stremioViewerRename struct {
	// Name renames the person; absent keeps the name.
	Name *string `json:"name,omitempty"`
	// DolbyVision is whether the person's TV shows Dolby Vision: "yes",
	// "no" or "" (not known); absent keeps the choice.
	DolbyVision *string `json:"dolby_vision,omitempty"`
	// Device sets playback preference. An empty string restores automatic ordering.
	Device *string `json:"device,omitempty"`
	// Language is the person's language preference: "danish_audio",
	// "danish_subtitles" or "" (no requirement); absent keeps the choice.
	Language *string `json:"language,omitempty"`
	// MaxConcurrentStreams limits simultaneous active watches for this viewer (0 = unlimited, 1-5).
	MaxConcurrentStreams *int `json:"max_concurrent_streams,omitempty"`
	// Profile moves a kids-addon viewer between "teen" (Unge) and "kids"
	// (Børn); the adult profile "main" cannot be changed.
	Profile *string `json:"profile,omitempty"`
	// ExpiresInHours sets a new end for the address counted from now
	// (1-8760); 0 removes the end so the address works until removed.
	ExpiresInHours *int `json:"expires_in_hours,omitempty"`
}

func (server *Server) renameStremioViewer(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremioViewerRename
	if err := decodeJSON(request, &input, 4<<10); err != nil || (input.Name == nil && input.DolbyVision == nil && input.Device == nil && input.Language == nil && input.MaxConcurrentStreams == nil && input.Profile == nil && input.ExpiresInHours == nil) {
		writeError(writer, http.StatusBadRequest, "invalid_json", "provide a name, device, Dolby Vision choice, language, max_concurrent_streams, profile or expires_in_hours")
		return
	}
	if input.DolbyVision != nil && !stremio.ValidDolbyVision(*input.DolbyVision) {
		writeError(writer, http.StatusBadRequest, "invalid_dolby_vision", "dolby_vision must be yes, no or empty")
		return
	}
	if input.Device != nil && !stremio.ValidDevice(*input.Device) {
		writeError(writer, http.StatusBadRequest, "invalid_device", "device must be 4k, hd, mobile or empty")
		return
	}
	if input.Language != nil && !stremio.ValidLanguage(*input.Language) {
		writeError(writer, http.StatusBadRequest, "invalid_language", "language must be danish_audio, danish_subtitles or empty")
		return
	}
	if input.MaxConcurrentStreams != nil && !stremio.ValidMaxConcurrentStreams(*input.MaxConcurrentStreams) {
		writeError(writer, http.StatusBadRequest, "invalid_max_concurrent_streams", "max_concurrent_streams must be 0 (unlimited) or between 1 and 5")
		return
	}
	if input.Profile != nil && *input.Profile != "teen" && *input.Profile != "kids" {
		writeError(writer, http.StatusBadRequest, "invalid_profile", "profile can only move a kids-addon viewer between teen and kids")
		return
	}
	var expiresAt *time.Time
	if input.ExpiresInHours != nil {
		end, ok := guestPassEnd(*input.ExpiresInHours, time.Now())
		if !ok {
			writeError(writer, http.StatusBadRequest, "invalid_expiry", "expires_in_hours must be between 0 (no end) and 8760")
			return
		}
		expiresAt = &end
	}
	viewer, err := server.stremio.UpdateViewer(request.PathValue("name"), input.Name, input.DolbyVision, input.Device, input.MaxConcurrentStreams, input.Profile, expiresAt)
	if err == nil && input.Language != nil {
		if control, ok := server.stremio.(interface {
			UpdateViewerLanguage(string, *string) (stremio.ViewerLink, error)
		}); ok {
			viewer, err = control.UpdateViewerLanguage(viewer.Name, input.Language)
		} else {
			viewer.Language = *input.Language
		}
	}
	switch {
	case errors.Is(err, stremio.ErrViewerNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "no viewer with that name")
	case errors.Is(err, stremio.ErrViewerExists):
		writeError(writer, http.StatusConflict, "viewer_exists", "a viewer with that name already exists")
	case errors.Is(err, stremio.ErrViewerInvalid):
		writeError(writer, http.StatusBadRequest, "invalid_viewer", "a viewer needs a name of 1-40 characters, and only Unge (teen) and Børn (kids) viewers can switch profile")
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "viewer_not_saved", "the viewer could not be saved")
	default:
		writeJSON(writer, http.StatusOK, dataEnvelope{Data: viewer})
	}
}
