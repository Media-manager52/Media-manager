package httpapi

import (
	"errors"
	"net/http"

	"github.com/media-manager/media-manager/internal/stremio"
)

func (s *Server) catalogProfiles(w http.ResponseWriter, r *http.Request) {
	if s.stremio == nil {
		writeJSON(w, http.StatusOK, dataEnvelope{Data: []stremio.CatalogProfile{}})
		return
	}
	profiles, err := s.stremio.CatalogProfiles(r.Context(), r.URL.Query().Get("summary") == "true")
	if err != nil {
		writeError(w, 500, "catalog_unavailable", "could not read catalog status")
		return
	}
	writeJSON(w, 200, dataEnvelope{Data: profiles})
}

func (s *Server) catalogRow(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	row, ok := s.stremio.CatalogRow(r.PathValue("profile"), r.PathValue("row"))
	if !ok {
		writeError(w, 404, "catalog_missing", "unknown catalog row")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: row})
}

func (s *Server) startCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	profile := r.PathValue("profile")
	err := s.stremio.StartCatalog(profile, func() error { return s.store.RecordCatalogBuildRequest(r.Context(), profile) })
	switch {
	case errors.Is(err, stremio.ErrCatalogMissing):
		writeError(w, 404, "catalog_missing", "unknown catalog profile")
	case errors.Is(err, stremio.ErrCatalogBusy):
		writeError(w, 409, "catalog_busy", "another build is running")
	case errors.Is(err, stremio.ErrCatalogDisabled):
		writeError(w, 409, "catalog_disabled", "catalog builder is disabled")
	case err != nil:
		writeError(w, 500, "catalog_start_failed", "could not start the catalog build")
	default:
		writeJSON(w, http.StatusAccepted, dataEnvelope{Data: map[string]string{"profile": profile}})
	}
}
