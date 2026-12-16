package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

func (server *Server) systemInfo(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]any{
		"version":                  server.config.Version,
		"commit":                   server.config.Commit,
		"schema_version":           postgres.CurrentSchemaVersion,
		"owner_only":               true,
		"browser_auth":             "gateway_basic_auth",
		"api_auth":                 "server_injected_owner_bearer",
		"seerr_webhook_enabled":    server.config.SeerrEnabled,
		"metadata_providers":       server.metadataProviderStates(request.Context()),
		"altmount_source_policy":   "read_only",
		"publication_type":         "plex_safe_symlink",
		"upgrade_replacement_gate": "plex_path_and_identity_confirmation",
		"recycle_retention_days":   30,
		"acquisition_limits":       server.store.AcquisitionLimits(),
		"public_edge_owner":        "Cosmos Cloud",
		"machine_api_keys":         false,
		"api_prefix":               "/api/v1",
		"started_at":               server.readySince,
		"checked_at":               time.Now().UTC(),
	}})
}

type dashboardResponse struct {
	postgres.DashboardSnapshot
	BackgroundTasksEnabled bool `json:"background_tasks_enabled"`
}

func (server *Server) dashboard(writer http.ResponseWriter, request *http.Request) {
	snapshot, err := server.store.Dashboard(request.Context(), time.Now().UTC())
	if err != nil {
		writeDatabaseError(writer, err, "could not load dashboard")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: dashboardResponse{DashboardSnapshot: snapshot, BackgroundTasksEnabled: server.config.BackgroundTasksEnabled}})
}

func (server *Server) listSources(writer http.ResponseWriter, request *http.Request) {
	items, err := server.store.ListSourceStatuses(request.Context())
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load sources")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: items, Meta: map[string]int{"count": len(items)}})
}

func (server *Server) systemHealth(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), 3*time.Second)
	defer cancel()
	snapshot, err := server.store.SystemHealth(ctx, time.Now().UTC())
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "health_unavailable", "component health could not be loaded")
		return
	}
	snapshot.Mounts = altMountMountHealth(snapshot.Components, acquisition.CheckAltMountMount)
	response := systemHealthResponse{SystemHealthSnapshot: snapshot}
	views, checkedAt := server.plexAltMountViews(1500 * time.Millisecond)
	response.PlexAltMount = views
	if !checkedAt.IsZero() {
		response.PlexAltMountCheckedAt = &checkedAt
	}
	response.PersistQueues = []stremio.PersistQueueStats{}
	if server.stremio != nil {
		response.PersistQueues = server.stremio.PersistQueues()
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: response})
}

// systemHealthResponse adds whether each Plex server can read AltMount's
// files where its library roots say it does.
type systemHealthResponse struct {
	postgres.SystemHealthSnapshot
	PlexAltMount          []acquisition.PlexAltMountView `json:"plex_altmount"`
	PlexAltMountCheckedAt *time.Time                     `json:"plex_altmount_checked_at,omitempty"`
	PersistQueues         []stremio.PersistQueueStats    `json:"persist_queues"`
}

// altMountMountHealth probes the read-only output root of every enabled
// AltMount client. AltMount's API can be healthy while its FUSE mount is gone
// from this container, so the mount is reported separately.
func altMountMountHealth(components []postgres.SourceStatus, check func(string) error) []postgres.MountHealth {
	mounts := []postgres.MountHealth{}
	for _, component := range components {
		if component.Kind != "altmount" || !component.Enabled {
			continue
		}
		var config struct {
			LocalReadOnlyRoot string `json:"local_read_only_root"`
		}
		_ = json.Unmarshal(component.Config, &config)
		mount := postgres.MountHealth{IntegrationID: component.ID, Name: component.Name, Path: config.LocalReadOnlyRoot, State: "available"}
		if err := check(config.LocalReadOnlyRoot); err != nil {
			mount.State, mount.Detail = "unavailable", err.Error()
		}
		mounts = append(mounts, mount)
	}
	return mounts
}

func (server *Server) live(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]any{"status": "live", "version": server.config.Version, "time": time.Now().UTC()}})
}

func (server *Server) ready(writer http.ResponseWriter, request *http.Request) {
	ctx, cancel := context.WithTimeout(request.Context(), 2*time.Second)
	defer cancel()
	if err := server.store.Ready(ctx); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "not_ready", "database or schema is not ready")
		return
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: map[string]any{"status": "ready", "since": server.readySince}})
}
