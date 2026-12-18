package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/postgres"
)

// The setup surface lets the owner connect Media Manager from the website:
// store a connection's secret encrypted, edit Plex/AltMount/Seerr connections,
// check that a connection works, pick a Plex library for a new library root,
// and see what is still missing.

type saveSecretInput struct {
	Value string `json:"value"`
}

type connectionCheck struct {
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// SetupStep is one item of the website's "Kom i gang" checklist.
type SetupStep struct {
	ID       string `json:"id"`
	Done     bool   `json:"done"`
	Optional bool   `json:"optional"`
	Detail   string `json:"detail"`
}

type setupStatus struct {
	Complete             bool        `json:"complete"`
	SecretStorageEnabled bool        `json:"secret_storage_enabled"`
	ServarrEnabled       bool        `json:"servarr_enabled"`
	SeerrIntakeEnabled   bool        `json:"seerr_intake_enabled"`
	Steps                []SetupStep `json:"steps"`
}

func (server *Server) saveIntegrationSecret(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "integration")
	if !ok {
		return
	}
	if server.config.IntegrationSecrets == nil {
		writeError(writer, http.StatusServiceUnavailable, "secret_storage_unavailable", integrationsecrets.ErrUnavailable.Error())
		return
	}
	var input saveSecretInput
	if err := decodeJSON(request, &input, 16<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "send {\"value\": \"...\"}")
		return
	}
	err := server.config.IntegrationSecrets.Save(request.Context(), id, input.Value, time.Now().UTC())
	clear([]byte(input.Value))
	var refusal postgres.ActionRefusal
	switch {
	case errors.Is(err, integrationsecrets.ErrInvalidSecret):
		writeError(writer, http.StatusBadRequest, "invalid_secret", err.Error())
		return
	case errors.Is(err, postgres.ErrNotFound):
		writeError(writer, http.StatusNotFound, "not_found", "integration was not found")
		return
	case errors.As(err, &refusal):
		writeErrorHint(writer, http.StatusBadRequest, refusal.Code, refusal.Message, refusal.Hint)
		return
	case err != nil:
		writeError(writer, http.StatusInternalServerError, "secret_save_failed", "the secret could not be saved")
		return
	}
	integration, err := server.store.Integration(request.Context(), id)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load the integration")
		return
	}
	if integration.Kind == "tmdb" {
		server.tmdbChanged()
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: integration})
}

func (server *Server) updateIntegrationConnection(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "integration")
	if !ok {
		return
	}
	var input postgres.IntegrationConnectionPatch
	if err := decodeJSON(request, &input, 8<<10); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "request body is invalid")
		return
	}
	integration, err := server.store.UpdateIntegrationConnection(request.Context(), id, input, time.Now().UTC())
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "integration was not found")
		return
	}
	var refusal postgres.ActionRefusal
	if errors.As(err, &refusal) {
		writeErrorHint(writer, http.StatusBadRequest, refusal.Code, refusal.Message, refusal.Hint)
		return
	}
	if err != nil {
		writeConflict(writer, err, "settings_update_failed", "the connection could not be changed")
		return
	}
	if integration.Kind == "tmdb" {
		server.tmdbChanged()
	}
	requeued, _ := server.store.RequeueSeerrNeedsConfiguration(request.Context(), time.Now().UTC())
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: integration, Meta: map[string]int{"seerr_requests_requeued": requeued}})
}

// resolveSecret resolves a secret_ref the same way the workers do.
func (server *Server) resolveSecret(reference string) (string, error) {
	if server.config.ResolveSecret == nil {
		return "", errors.New("secret resolution is unavailable")
	}
	return server.config.ResolveSecret(reference)
}
