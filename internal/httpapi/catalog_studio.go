package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
	"github.com/media-manager/media-manager/internal/stremio"
)

type catalogVersionView struct {
	ID        string    `json:"id"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type catalogStudioView struct {
	stremio.CatalogConfig
	// Versions are earlier settings, newest first; each can be restored.
	Versions []catalogVersionView `json:"versions"`
}

type catalogConfigInput struct {
	// Config is the whole settings document (libraries, rows, episodes_exclude).
	Config json.RawMessage `json:"config"`
	// Note says what changed; it is shown in the version history.
	Note string `json:"note,omitempty"`
}

type catalogSaveResult struct {
	Lint stremio.CatalogLint `json:"lint"`
}

type catalogLintResult struct {
	Lint stremio.CatalogLintReport `json:"lint"`
}

type catalogPreviewInput struct {
	Config json.RawMessage `json:"config"`
	RowID  string          `json:"row_id"`
}

const maxCatalogConfigBytes = 2 << 20

func catalogErrorStatus(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, stremio.ErrCatalogMissing):
		writeError(w, http.StatusNotFound, "catalog_missing", "unknown catalog profile")
	case errors.Is(err, stremio.ErrCatalogDisabled):
		writeError(w, http.StatusConflict, "catalog_disabled", "this profile has no curated catalog settings")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "catalog_unavailable", "the catalog settings could not be read or saved")
	default:
		return false
	}
	return true
}

func (s *Server) getCatalogConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	profile := r.PathValue("profile")
	config, err := s.stremio.CatalogConfig(profile)
	if catalogErrorStatus(w, err) {
		return
	}
	versions, err := s.store.ListCatalogVersions(r.Context(), profile)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "catalog_unavailable", "the version history could not be read")
		return
	}
	view := catalogStudioView{CatalogConfig: config, Versions: []catalogVersionView{}}
	for _, version := range versions {
		view.Versions = append(view.Versions, catalogVersionView{ID: version.ID.String(), Note: version.Note, CreatedAt: version.CreatedAt})
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: view})
}

func (s *Server) checkCatalogConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	var input catalogConfigInput
	if err := decodeJSON(r, &input, maxCatalogConfigBytes); err != nil || len(input.Config) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"config\": {...}}")
		return
	}
	lint, err := s.stremio.CheckCatalogConfig(r.PathValue("profile"), input.Config)
	if catalogErrorStatus(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: catalogSaveResult{Lint: lint}})
}

// lintCatalogConfig runs the advisory catalog linter against the proposed
// settings. Warnings never block saving; errors are reported for the UI to
// show before anything is written.
func (s *Server) lintCatalogConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	var input catalogConfigInput
	if err := decodeJSON(r, &input, maxCatalogConfigBytes); err != nil || len(input.Config) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"config\": {...}}")
		return
	}
	lint, err := s.stremio.LintCatalogConfig(r.PathValue("profile"), input.Config)
	if catalogErrorStatus(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: catalogLintResult{Lint: lint}})
}

// previewCatalogRow shows the first 12 posters Nuvio would show for one row
// in the proposed settings, using the current snapshot without saving.
func (s *Server) previewCatalogRow(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	var input catalogPreviewInput
	if err := decodeJSON(r, &input, maxCatalogConfigBytes); err != nil || len(input.Config) == 0 || strings.TrimSpace(input.RowID) == "" {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"config\": {...}, \"row_id\": \"...\"}")
		return
	}
	preview, found, err := s.stremio.PreviewCatalogRow(r.PathValue("profile"), input.Config, strings.TrimSpace(input.RowID))
	if errors.Is(err, stremio.ErrCatalogInvalid) {
		writeError(w, http.StatusBadRequest, "invalid_json", "config must be valid JSON")
		return
	}
	if catalogErrorStatus(w, err) {
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "catalog_missing", "unknown catalog row")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: preview})
}

// saveCatalog saves raw as the profile's settings, keeping the old ones as a
// version with note.
func (s *Server) saveCatalog(w http.ResponseWriter, r *http.Request, raw []byte, note string) {
	profile := r.PathValue("profile")
	lint, err := s.stremio.SaveCatalogConfig(profile, raw, func(previous []byte) error {
		if len(previous) == 0 {
			return nil
		}
		_, err := s.store.SaveCatalogVersion(r.Context(), profile, previous, note, time.Now())
		return err
	})
	if errors.Is(err, stremio.ErrCatalogInvalid) {
		writeJSON(w, http.StatusUnprocessableEntity, dataEnvelope{Data: catalogSaveResult{Lint: lint}})
		return
	}
	if catalogErrorStatus(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: catalogSaveResult{Lint: lint}})
}

func (s *Server) putCatalogConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	var input catalogConfigInput
	if err := decodeJSON(r, &input, maxCatalogConfigBytes); err != nil || len(input.Config) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_json", "request body must be {\"config\": {...}, \"note\": \"...\"}")
		return
	}
	note := input.Note
	if note == "" {
		note = "Før ændring i Katalogstudie"
	}
	s.saveCatalog(w, r, input.Config, note)
}

func (s *Server) restoreBuiltinCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	builtin, err := s.stremio.BuiltinCatalogConfig(r.PathValue("profile"))
	if catalogErrorStatus(w, err) {
		return
	}
	s.saveCatalog(w, r, builtin, "Før skift til de indbyggede indstillinger")
}

func (s *Server) restoreCatalogVersion(w http.ResponseWriter, r *http.Request) {
	if !s.requireStremio(w) {
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no catalog version with that id")
		return
	}
	definition, err := s.store.CatalogVersionDefinition(r.Context(), r.PathValue("profile"), id)
	if errors.Is(err, streamingstore.ErrCatalogVersionNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "no catalog version with that id")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "catalog_unavailable", "the version could not be read")
		return
	}
	s.saveCatalog(w, r, definition, "Før gendannelse af en tidligere version")
}
