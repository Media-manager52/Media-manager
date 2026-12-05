package main

import (
	"context"
	"errors"

	"github.com/media-manager/media-manager/internal/adapters/metadataproviders"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/postgres"
)

// metadataSetup is where title search and descriptive metadata come from.
type metadataSetup struct {
	// TMDB comes from TMDB_ACCESS_TOKEN or the TMDB connection saved on the
	// website; a token saved there takes effect without a restart.
	TMDB *metadataproviders.TMDBSource
	// Plex answers title search with the default Plex connection's token
	// when neither Seerr nor TMDB can.
	Plex    *metadataproviders.PlexDiscovery
	Service *metadataservice.Service
	States  map[string]string
}

// loadMetadata connects the metadata providers from the environment and the
// website's connections.
func loadMetadata(store *postgres.Store, resolveSecret func(string) (string, error), seerrEnabled bool) (metadataSetup, error) {
	tmdbToken := optionalSecret("TMDB_ACCESS_TOKEN")
	if tmdbToken != "" {
		if _, err := metadataproviders.NewTMDB(metadataproviders.TMDBConfig{AccessToken: tmdbToken}, nil); err != nil {
			return metadataSetup{}, err
		}
	}
	setup := metadataSetup{
		TMDB: &metadataproviders.TMDBSource{EnvironmentToken: tmdbToken, Resolve: func(ctx context.Context) (string, error) {
			return websiteSecret(ctx, store, resolveSecret, "tmdb")
		}},
		Plex: &metadataproviders.PlexDiscovery{Token: func(ctx context.Context) (string, error) {
			return websiteSecret(ctx, store, resolveSecret, "plex")
		}},
	}
	var tvdbClient *metadataproviders.TVDBClient
	tvdbKey, tvdbPIN := optionalSecret("TVDB_API_KEY"), optionalSecret("TVDB_SUBSCRIBER_PIN")
	if tvdbPIN != "" && tvdbKey == "" {
		return metadataSetup{}, errors.New("TVDB_SUBSCRIBER_PIN requires TVDB_API_KEY")
	}
	if tvdbKey != "" {
		var err error
		if tvdbClient, err = metadataproviders.NewTVDB(metadataproviders.TVDBConfig{APIKey: tvdbKey, SubscriberPIN: tvdbPIN}, nil); err != nil {
			return metadataSetup{}, err
		}
	}
	var simklClient *metadataproviders.SimklClient
	if clientID := optionalSecret("SIMKL_CLIENT_ID"); clientID != "" {
		var err error
		if simklClient, err = metadataproviders.NewSimkl(metadataproviders.SimklConfig{ClientID: clientID, AppName: "Media Manager", AppVersion: version}, nil); err != nil {
			return metadataSetup{}, err
		}
	}
	setup.Service = newMetadataService(setup.TMDB, tvdbClient, simklClient)
	setup.States = map[string]string{"tmdb": "not_configured", "tvdb": "not_configured", "simkl": "not_configured", "imdb": "identity_only"}
	if seerrEnabled {
		setup.States["tmdb"] = "seerr_fallback"
	}
	if tmdbToken != "" {
		setup.States["tmdb"] = "direct_configured"
	}
	if tvdbClient != nil {
		setup.States["tvdb"] = "direct_configured"
	}
	if simklClient != nil {
		setup.States["simkl"], setup.States["imdb"] = "direct_configured", "via_simkl_when_available"
	}
	return setup, nil
}

// newMetadataService wires only the direct metadata providers that are
// configured. An unconfigured provider stays a nil interface: storing a nil
// client pointer would make the interface non-nil, so enrichment would call
// Lookup on a nil client and crash the worker.
func newMetadataService(tmdb *metadataproviders.TMDBSource, tvdb *metadataproviders.TVDBClient, simkl *metadataproviders.SimklClient) *metadataservice.Service {
	service := &metadataservice.Service{}
	if tmdb != nil {
		service.TMDB = tmdb
	}
	if tvdb != nil {
		service.TVDB = tvdb
	}
	if simkl != nil {
		service.Simkl = simkl
	}
	return service
}
