package httpapi

import (
	"net/http"
	"time"
)

// modulesSetting is which optional parts of Media Manager the website shows.
type modulesSetting struct {
	// PlexLibrary shows the Plex library and acquisition pages (Bibliotek,
	// Tilføj, Kalender, Kræver handling, Anmodninger, Arbejde, Find
	// manglende). Off hides them from the menu; nothing is deleted and the
	// pages still open from a direct link.
	PlexLibrary bool `json:"plex_library"`
}

type modulesInput struct {
	PlexLibrary *bool `json:"plex_library,omitempty"`
}

const modulesKey = "modules"

func (s *Server) loadModules(r *http.Request) (modulesSetting, error) {
	modules := modulesSetting{PlexLibrary: true}
	_, err := s.store.RuntimeSetting(r.Context(), modulesKey, &modules)
	return modules, err
}

func (s *Server) getModules(w http.ResponseWriter, r *http.Request) {
	modules, err := s.loadModules(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_unavailable", "the settings could not be read")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: modules})
}

func (s *Server) updateModules(w http.ResponseWriter, r *http.Request) {
	var input modulesInput
	if err := decodeJSON(r, &input, 1<<10); err != nil || input.PlexLibrary == nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "provide plex_library")
		return
	}
	modules, err := s.loadModules(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "settings_unavailable", "the settings could not be read")
		return
	}
	modules.PlexLibrary = *input.PlexLibrary
	if err := s.store.SetRuntimeSetting(r.Context(), modulesKey, modules, time.Now()); err != nil {
		writeError(w, http.StatusInternalServerError, "settings_not_saved", "the settings could not be saved")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: modules})
}
