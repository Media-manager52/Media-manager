package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

func (server *Server) setupStatus(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	integrations, err := server.store.ListIntegrations(ctx)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load integrations")
		return
	}
	roots, err := server.store.ListLibraryRoots(ctx)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load library roots")
		return
	}
	profiles, err := server.store.ListQualityProfiles(ctx)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "database_error", "could not load quality profiles")
		return
	}
	modules, err := server.loadModules(request)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, "settings_unavailable", "the settings could not be read")
		return
	}
	status := setupStatus{
		SecretStorageEnabled: server.config.IntegrationSecrets != nil,
		ServarrEnabled:       strings.TrimSpace(server.config.ServarrAPIKey) != "",
		SeerrIntakeEnabled:   server.config.SeerrEnabled,
	}
	defaultConnection := func(kind string) (postgres.Integration, bool) {
		for _, integration := range integrations {
			if integration.Kind == kind && integration.Enabled && integration.Default {
				return integration, true
			}
		}
		return postgres.Integration{}, false
	}
	plexStep := SetupStep{ID: "plex", Detail: "Add Plex and its token"}
	if integration, ok := defaultConnection("plex"); ok {
		plexStep.Done = strings.TrimSpace(integration.SecretRef) != ""
		plexStep.Detail = integration.Name
		if !plexStep.Done {
			plexStep.Detail = "Save the Plex token"
		}
	}
	altMountStep := SetupStep{ID: "altmount", Detail: "Add AltMount"}
	if integration, ok := defaultConnection("altmount"); ok {
		altMountStep.Done, altMountStep.Detail = true, integration.Name
	}
	usenetStep := SetupStep{ID: "usenet", Detail: "Add your news-server login under Usenet servers"}
	if integration, ok := defaultConnection("altmount"); ok {
		usenetStep = server.usenetSetupStep(ctx, integration)
	}
	indexerStep := SetupStep{ID: "indexer", Detail: "Add an indexer and commission it"}
	commissioned := 0
	for _, integration := range integrations {
		var config struct {
			ModeVerified bool `json:"mode_verified"`
		}
		_ = json.Unmarshal(integration.Config, &config)
		if (integration.Kind == "newznab" || integration.Kind == "oldboys") && integration.Enabled && config.ModeVerified {
			commissioned++
		}
	}
	if commissioned > 0 {
		indexerStep.Done, indexerStep.Detail = true, strconv.Itoa(commissioned)+" commissioned"
	}
	rootStep := func(kind catalog.MediaKind, id string) SetupStep {
		step := SetupStep{ID: id, Detail: "Add a library folder and make it the default"}
		for _, root := range roots {
			if root.MediaKind == kind && root.Enabled && root.Default && root.PlexLibraryID != "" {
				step.Done, step.Detail = true, root.Name
			}
		}
		return step
	}
	profileStep := func(kind catalog.MediaKind, id string) SetupStep {
		step := SetupStep{ID: id, Detail: "Choose a default quality profile"}
		for _, profile := range profiles {
			if profile.MediaKind == kind && profile.Enabled && profile.Default {
				step.Done, step.Detail = true, profile.Name
			}
		}
		return step
	}
	// TMDB powers title search, posters and descriptions. Seerr's TMDB proxy
	// covers search, so the step is optional only while Seerr is connected.
	metadataStep := SetupStep{ID: "metadata", Optional: server.config.MetadataProvider != nil, Detail: "Add TMDB under Connections for title search, posters and descriptions"}
	switch server.metadataProviderStates(ctx)["tmdb"] {
	case "direct_configured":
		metadataStep.Done, metadataStep.Detail = true, "TMDB"
	case "seerr_fallback":
		metadataStep.Done, metadataStep.Detail = true, "TMDB via Seerr"
	}
	// Without TMDB or Seerr, Plex's metadata service answers title search, so
	// a TMDB token becomes optional once Plex is connected.
	if !metadataStep.Done && server.config.PlexDiscovery != nil && server.config.PlexDiscovery.Configured(ctx) {
		metadataStep.Done, metadataStep.Optional, metadataStep.Detail = true, true, "Plex"
	}
	player := server.playerSetupStep(!modules.PlexLibrary)
	// Every row in Nuvio and Stremio is built from TMDB, and neither Seerr nor
	// Plex can stand in for its key. Somebody who only uses Plex can do without.
	if server.stremio != nil && server.stremio.CatalogsMissTMDB(ctx) {
		metadataStep.Done, metadataStep.Detail = false, "Add TMDB under Connections; the catalogs in Nuvio and Stremio stay empty without it"
		metadataStep.Optional = metadataStep.Optional && modules.PlexLibrary && !player.Done
	}
	seerrStep := SetupStep{ID: "seerr", Optional: true, Detail: "Connect Seerr to take requests from it"}
	if integration, ok := defaultConnection("seerr"); ok {
		seerrStep.Detail = integration.Name
		seerrStep.Done = server.config.SeerrEnabled
		if !seerrStep.Done {
			seerrStep.Detail = integration.Name + " is saved; Seerr intake starts after the API restarts with it configured"
			var config struct {
				BaseURL   string `json:"base_url"`
				AllowHTTP bool   `json:"allow_http"`
			}
			// Saved before addresses were checked: no restart helps.
			if json.Unmarshal(integration.Config, &config) == nil && !postgres.ValidServiceURL(config.BaseURL, config.AllowHTTP) {
				seerrStep.Detail = integration.Name + " is saved with an address that does not start with http:// or https://"
			}
		}
	}
	// Without the Plex library module nothing is put in Plex, so its steps
	// would only stand in the way of somebody who uses Nuvio or Stremio.
	if modules.PlexLibrary {
		status.Steps = []SetupStep{plexStep, altMountStep, usenetStep, indexerStep,
			rootStep(catalog.KindMovie, "movie_root"), rootStep(catalog.KindSeries, "series_root"),
			profileStep(catalog.KindMovie, "movie_profile"), profileStep(catalog.KindSeries, "series_profile"),
			metadataStep, player, seerrStep}
	} else {
		status.Steps = []SetupStep{altMountStep, usenetStep, indexerStep, metadataStep, player}
	}
	status.Complete = true
	for _, step := range status.Steps {
		if !step.Optional && !step.Done {
			status.Complete = false
		}
	}
	writeJSON(writer, http.StatusOK, dataEnvelope{Data: status})
}

// playerSetupStep is the step where Media Manager is installed in Nuvio or
// Stremio. It is done when a person has an own address or something was played
// with the shared one.
func (server *Server) playerSetupStep(required bool) SetupStep {
	step := SetupStep{ID: "player", Optional: !required, Detail: "Install Media Manager in Nuvio or Stremio"}
	if server.stremio == nil {
		step.Detail = "Turn on the Stremio and Nuvio addon"
		return step
	}
	if people := len(server.stremio.Viewers()); people > 0 {
		step.Done, step.Detail = true, strconv.Itoa(people)+" people"
	} else if live, history := server.stremio.Playback(false); len(live)+len(history) > 0 {
		step.Done, step.Detail = true, "Shared address"
	}
	return step
}

// usenetSetupStep asks the default AltMount whether it has an enabled news
// server with a password. Without one nothing can be downloaded. The answer is
// cached for a minute because the overview reads setup status on every visit
// and each read is an AltMount login.
func (server *Server) usenetSetupStep(ctx context.Context, integration postgres.Integration) SetupStep {
	server.usenetStepMu.Lock()
	defer server.usenetStepMu.Unlock()
	cached := server.usenetStep
	if cached.integration == integration.ID && cached.updatedAt.Equal(integration.UpdatedAt) && time.Since(cached.checkedAt) < time.Minute {
		return cached.step
	}
	step := SetupStep{ID: "usenet", Detail: "AltMount did not answer; open Usenet servers to check"}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if client, err := acquisition.AltMountProviderClient(ctx, integration, server.resolveSecret, nil); err == nil {
		servers, listErr := client.ListProviders(ctx)
		client.Logout(ctx)
		if listErr == nil {
			step.Detail = "Add your news-server login under Usenet servers"
			ready := 0
			for _, candidate := range servers {
				if candidate.Enabled && candidate.PasswordSet {
					ready++
				}
			}
			if ready > 0 {
				step.Done, step.Detail = true, strconv.Itoa(ready)+" news servers"
			}
		}
	}
	server.usenetStep = cachedSetupStep{step: step, integration: integration.ID, updatedAt: integration.UpdatedAt, checkedAt: time.Now()}
	return step
}

type cachedSetupStep struct {
	step        SetupStep
	integration uuid.UUID
	updatedAt   time.Time
	checkedAt   time.Time
}

// forgetUsenetStep drops the cached Usenet step after a server change, so the
// next setup status asks AltMount again.
func (server *Server) forgetUsenetStep() {
	server.usenetStepMu.Lock()
	server.usenetStep = cachedSetupStep{}
	server.usenetStepMu.Unlock()
}
