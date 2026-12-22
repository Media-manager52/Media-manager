package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/acquisition"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) checkConnection(ctx context.Context, integration postgres.Integration) connectionCheck {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch integration.Kind {
	case "plex":
		libraries, err := acquisition.PlexLibraries(ctx, integration, server.resolveSecret)
		if err != nil {
			return connectionCheck{Detail: safeConnectionError(err)}
		}
		return connectionCheck{OK: true, Detail: "Plex answered and shows " + strconv.Itoa(len(libraries)) + " libraries"}
	case "altmount":
		if err := acquisition.CheckAltMount(ctx, integration, server.resolveSecret, nil); err != nil {
			return connectionCheck{Detail: safeConnectionError(err)}
		}
		return connectionCheck{OK: true, Detail: "AltMount accepted the login and its files are visible"}
	case "seerr":
		if err := acquisition.CheckSeerr(ctx, integration, server.resolveSecret); err != nil {
			return connectionCheck{Detail: safeConnectionError(err)}
		}
		return connectionCheck{OK: true, Detail: "Seerr accepted the API key"}
	case "tmdb":
		token, err := server.resolveSecret(integration.SecretRef)
		if err != nil || strings.TrimSpace(token) == "" {
			return connectionCheck{Detail: "save the TMDB read access token first"}
		}
		if err := metadataservice.CheckTMDBToken(ctx, token); err != nil {
			return connectionCheck{Detail: "TMDB did not accept the token; use the long \"API Read Access Token\", not the short API key"}
		}
		server.tmdbChanged()
		return connectionCheck{OK: true, Detail: "TMDB accepted the token; title search uses it"}
	case "mdblist":
		key, err := server.resolveSecret(integration.SecretRef)
		if err != nil || strings.TrimSpace(key) == "" {
			return connectionCheck{Detail: "save the MDBList API key first"}
		}
		if err := metadataservice.CheckMDBListKey(ctx, key); err != nil {
			if errors.Is(err, metadataservice.ErrMDBListKeyRefused) {
				return connectionCheck{Detail: "MDBList did not accept the API key; copy it from mdblist.com/preferences"}
			}
			return connectionCheck{Detail: "MDBList could not be reached; try again later"}
		}
		return connectionCheck{OK: true, Detail: "MDBList accepted the API key"}
	default:
		return connectionCheck{Detail: "an indexer is checked by commissioning it"}
	}
}

func (server *Server) tmdbChanged() {
	if server.config.TMDBChanged != nil {
		server.config.TMDBChanged()
	}
	if server.stremio != nil {
		server.stremio.TMDBChanged()
	}
}

// metadataProviderStates reports each metadata provider; TMDB is live because
// its token can be saved on the website after start.
func (server *Server) metadataProviderStates(ctx context.Context) map[string]string {
	states := make(map[string]string, len(server.config.MetadataProviderStates)+1)
	for name, state := range server.config.MetadataProviderStates {
		states[name] = state
	}
	if server.config.TMDBDiscovery != nil && server.config.TMDBDiscovery.Configured(ctx) {
		states["tmdb"] = "direct_configured"
	} else if server.config.MetadataProvider != nil {
		states["tmdb"] = "seerr_fallback"
	} else {
		states["tmdb"] = "not_configured"
	}
	return states
}

// safeConnectionError keeps a connection error useful without echoing a URL
// that could carry a credential.
func safeConnectionError(err error) string {
	message := err.Error()
	if index := strings.Index(message, "://"); index >= 0 {
		return "the service could not be reached"
	}
	if len(message) > 300 {
		message = message[:300]
	}
	return message
}

func (server *Server) checkIntegration(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "integration")
	if !ok {
		return
	}
	integration, err := server.store.Integration(request.Context(), id)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(writer, http.StatusNotFound, "not_found", "integration was not found")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load the integration")
		return
	}
	result := server.checkConnection(request.Context(), integration)
	if err := server.store.RecordIntegrationCheck(request.Context(), id, result.OK, time.Now().UTC()); err != nil {
		slog.WarnContext(request.Context(), "could not record connection test", "integration_id", id.String(), "error", err)
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: result})
}

func (server *Server) listPlexLibraries(writer http.ResponseWriter, request *http.Request) {
	id, ok := pathUUID(writer, request, "integration")
	if !ok {
		return
	}
	integration, err := server.store.Integration(request.Context(), id)
	if errors.Is(err, postgres.ErrNotFound) || (err == nil && integration.Kind != "plex") {
		writeError(writer, http.StatusNotFound, "not_found", "Plex integration was not found")
		return
	}
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load the integration")
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), 20*time.Second)
	defer cancel()
	libraries, err := acquisition.PlexLibraries(ctx, integration, server.resolveSecret)
	if err != nil {
		writeError(writer, http.StatusBadGateway, "plex_unavailable", safeConnectionError(err))
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: libraries})
}
