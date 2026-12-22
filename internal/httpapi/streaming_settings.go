package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/stremio"
)

// streamingSettingsKey keeps the owner's live addon settings (runtime_settings).
const streamingSettingsKey = "streaming"

type streamingSettingsView struct {
	stremio.LiveSettings
	// Saved is false while the server's .env values are in use.
	Saved bool `json:"saved"`
}

func (server *Server) getStreamingSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var saved stremio.LiveSettings
	found, err := server.store.RuntimeSetting(request.Context(), streamingSettingsKey, &saved)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_unavailable", "the settings could not be read")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingSettingsView{LiveSettings: server.stremio.LiveSettings(), Saved: found}})
}

func (server *Server) putStreamingSettings(writer http.ResponseWriter, request *http.Request) {
	if !server.requireStremio(writer) {
		return
	}
	var input stremio.LiveSettings
	if err := decodeJSON(request, &input, 4<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_json", "request body must be the streaming settings")
		return
	}
	// Profiles not sent keep what is in effect now.
	current := server.stremio.LiveSettings()
	for id, profile := range input.Profiles {
		current.Profiles[id] = profile
	}
	current.PlaybackShield = input.PlaybackShield
	if err := server.stremio.ApplyLiveSettings(current); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_settings", err.Error())
		return
	}
	// A profile that is switched off now gets its settings back later.
	var saved stremio.LiveSettings
	if found, err := server.store.RuntimeSetting(request.Context(), streamingSettingsKey, &saved); err == nil && found {
		for id, profile := range saved.Profiles {
			if _, active := current.Profiles[id]; !active {
				current.Profiles[id] = profile
			}
		}
	}
	if err := server.store.SetRuntimeSetting(request.Context(), streamingSettingsKey, current, time.Now()); err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_not_saved", "the settings apply now but could not be saved for the next start")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: streamingSettingsView{LiveSettings: server.stremio.LiveSettings(), Saved: true}})
}

// ApplySavedStreamingSettings applies the owner's saved live settings once
// the addon runs (at start).
func (server *Server) ApplySavedStreamingSettings(ctx context.Context) error {
	if server.stremio == nil {
		return nil
	}
	var saved stremio.LiveSettings
	found, err := server.store.RuntimeSetting(ctx, streamingSettingsKey, &saved)
	if err != nil || !found {
		return err
	}
	// Settings of a profile that is switched off now stay saved; they must not
	// keep the others from getting theirs.
	active := server.stremio.LiveSettings().Profiles
	for id := range saved.Profiles {
		if _, ok := active[id]; !ok {
			delete(saved.Profiles, id)
		}
	}
	return server.stremio.ApplyLiveSettings(saved)
}
