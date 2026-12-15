package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/media-manager/media-manager/internal/ops"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/commissioning"
	"github.com/media-manager/media-manager/internal/httpapi"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/intake"
	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/plexaccess"
	"github.com/media-manager/media-manager/internal/plexlogin"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/quicksetup"
	"github.com/media-manager/media-manager/internal/stremio"
	"github.com/media-manager/media-manager/internal/webui"
)

// serve runs the server: it prepares the database and secrets, connects the
// services, starts the background work (unless BACKGROUND_TASKS=off) and the
// built-in Stremio addon, and answers HTTP until it is stopped.
func serve(store *postgres.Store) error {
	// Keep the newest log lines for System → Log; the console output is unchanged.
	logRing := ops.NewLogRing(1000)
	log.SetOutput(io.MultiWriter(os.Stderr, logRing.Writer()))
	if strings.EqualFold(os.Getenv("AUTO_MIGRATE"), "true") {
		if err := backupBeforeUpgrade(store); err != nil {
			return err
		}
		if err := postgres.Migrate(context.Background(), store.Pool); err != nil {
			return err
		}
	}
	// The AltMount installed together with Media Manager becomes its default
	// AltMount connection on the first start; an existing one is kept.
	if bundled := strings.TrimSpace(os.Getenv("BUNDLED_ALTMOUNT_URL")); bundled != "" {
		added, err := store.EnsureBundledAltMount(context.Background(), bundled, time.Now())
		if err != nil {
			return fmt.Errorf("bundled AltMount: %w", err)
		}
		if added {
			slog.Info("added the bundled AltMount as the default AltMount connection", "base_url", bundled)
		}
	}
	ownerToken, err := requiredSecret("OWNER_TOKEN")
	if err != nil {
		return err
	}
	integrationSecrets, secretKey, err := setupSecretStorage(store)
	if err != nil {
		return err
	}
	resolveSecret := connectionSecretResolver(integrationSecrets)
	seerr, err := loadSeerr(store, resolveSecret, integrationSecrets)
	if err != nil {
		return err
	}
	metadata, err := loadMetadata(store, resolveSecret, seerr.Enabled)
	if err != nil {
		return err
	}
	// INDEXER_STATED_LIMITS=off ignores the usage counters indexers state in
	// their answers: none is saved and none is applied to a reservation. Media
	// Manager's own reservations, pacing and cooldowns are unaffected.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("INDEXER_STATED_LIMITS")), "off") {
		postgres.IgnoreIndexerStatedLimits()
	}
	scheduler := indexers.NewScheduler(4, store)
	oldBoysCredentials, err := loadOldBoysCredentials(store, integrationSecrets, secretKey)
	if err != nil {
		return err
	}
	backup, err := loadBackupSettings(store)
	if err != nil {
		return err
	}
	commissionService := &commissioning.NewznabService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret}
	oldBoysCommission := &commissioning.OldBoysService{Store: store, Scheduler: scheduler, Credentials: oldBoysCredentials}
	browseService, streamPreparer := newViewerStreaming(store, scheduler, resolveSecret, oldBoysCredentials)
	playerToken, err := playerTokenFrom(optionalSecret("PLAYER_TOKEN"), ownerToken)
	if err != nil {
		return err
	}
	plexLogin, err := plexlogin.New(nil)
	if err != nil {
		return err
	}
	// Filled in when the built-in addon starts, before the API serves.
	stremioInfo := &httpapi.StremioAddon{}
	backgroundEnabled := backgroundTasksEnabled(os.Getenv("BACKGROUND_TASKS"))
	coreEnabled := coreBackgroundTasksEnabled(os.Getenv("CORE_BACKGROUND_TASKS"))
	api, err := httpapi.New(httpapi.Config{
		BackgroundTasksEnabled: backgroundEnabled,
		LogRing:                logRing,
		Host: &ops.Sampler{Disks: []ops.Disk{
			{Label: "Media Managers data", Path: "/var/lib/media-manager"},
			{Label: "Filmbibliotek", Path: "/libraries/movies"},
			{Label: "Seriebibliotek", Path: "/libraries/tv"},
		}},
		OwnerToken: ownerToken, PlayerToken: playerToken, Version: version, Commit: commit,
		Streaming: browseService, StreamPreparer: streamPreparer,
		OldBoysCredentials: oldBoysCredentials, CommissionOldBoys: oldBoysCommission.Commission, CommissionNewznab: commissionService.Commission,
		SeerrEnabled: seerr.Enabled, SeerrWebhookSecret: seerr.WebhookSecret, SeerrInstanceID: seerr.InstanceID, MetadataProvider: intake.SeerrProviderOrNil(seerr.Client),
		TMDBDiscovery: metadata.TMDB, PlexDiscovery: metadata.Plex, TMDBChanged: metadata.TMDB.Invalidate, MetadataEnricher: metadata.Service, MetadataProviderStates: metadata.States,
		StremioAddon:     stremioInfo,
		BackupConfigured: backup.Configured, BackupKeyFile: backup.KeyFile, BackupSchedule: backupScheduleView(backup, coreEnabled), BackupDirectory: backup.Directory, BackupOffsite: backup.Offsite, BackupOffsiteKind: backup.OffsiteKind, BackupOffsitePrefix: backup.OffsitePrefix,
		ServarrAPIKey: optionalSecret("SERVARR_API_KEY"), IntegrationSecrets: integrationSecrets, ResolveSecret: resolveSecret, PlexLogin: plexLogin,
		RecommendedSetup: &quicksetup.Service{Store: store, OpenPlex: quicksetup.OpenPlex(resolveSecret)}, PlexAccess: plexaccess.NewService(),
	}, store)
	if err != nil {
		return err
	}
	workerContext, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	var waitBackground func()
	if backgroundEnabled || coreEnabled {
		wait, err := startBackground(workerContext, background{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: oldBoysCredentials, Metadata: metadata, Seerr: seerr, Backup: backup}, backgroundMode{Acquisition: backgroundEnabled, Core: coreEnabled})
		if err != nil {
			return err
		}
		waitBackground = wait
		if !backgroundEnabled {
			slog.Info("acquisition background tasks disabled; running core backup, notification and cleanup lanes only")
		}
	} else {
		slog.Info("all background tasks disabled; serving library and viewer playback only")
	}
	mdblistKey := func(ctx context.Context) (string, error) {
		return websiteSecret(ctx, store, resolveSecret, "mdblist")
	}
	backends := stremioBackends{
		Viewers:         newPGViewerBackend(store, integrationSecrets),
		Playback:        newPGPlaybackBackend(store),
		ReleaseHealth:   newPGReleaseHealthBackend(store),
		Library:         newPGLibraryBackend(store),
		Support:         pgSupportBackend{store: store},
		Watchlist:       pgWatchlistBackend{store: store},
		ReleaseBans:     pgReleaseBanBackend{store: store},
		ReleaseFailures: pgReleaseFailureBackend{store: store},
		Insights:        newPGMeasurementInsightsBackend(store),
		Sharing:         pgSharingBackend{store: store},
		LimitRefusals:   pgLimitRefusalBackend{store: store},
		Lanes:           pgLanePauseBackend{store: store},
	}
	serveErr := serveHTTP(api, ownerToken, playerToken, stremio.Secrets{TMDBToken: metadata.TMDB.AccessToken, MDBListKey: mdblistKey}, backends, stremioInfo, stopWorker)
	stopWorker()
	if waitBackground != nil {
		waitBackground()
	}
	return serveErr
}

// setupSecretStorage opens the store for secrets entered on the website.
// The key is SECRET_ENCRYPTION_KEY, else the OldBoys key, else a key file
// Media Manager creates on first start (the Cosmos market install). Without
// any key, secrets can only come from environment variables.
func setupSecretStorage(store *postgres.Store) (*integrationsecrets.Service, string, error) {
	secretKey := optionalSecret(integrationsecrets.KeyReference)
	if secretKey == "" {
		secretKey = optionalSecret(oldboyscredentials.KeyReference)
	}
	if secretKey == "" {
		secretKey = ensureGeneratedSecretKey(store)
	}
	if secretKey == "" {
		return nil, "", nil
	}
	service, err := integrationsecrets.New(store, secretKey)
	return service, secretKey, err
}

// loadOldBoysCredentials opens the OldBoys login store: with its own key, or
// with the server key, which keeps each ciphertext bound to its own purpose
// by its associated data. A passphrase-style server key is not a valid
// OldBoys key, and the OldBoys form then stays unavailable.
func loadOldBoysCredentials(store *postgres.Store, integrationSecrets *integrationsecrets.Service, secretKey string) (*oldboyscredentials.Service, error) {
	if key := optionalSecret(oldboyscredentials.KeyReference); key != "" {
		return oldboyscredentials.New(store, key)
	}
	if integrationSecrets != nil {
		if service, err := oldboyscredentials.New(store, secretKey); err == nil {
			return service, nil
		}
	}
	return nil, nil
}

// newViewerStreaming builds viewer playback: release lists for any title and
// AltMount stream preparation. Preparation needs AltMount's API key (its
// stream endpoint accepts nothing else): ALTMOUNT_API_KEY, or, for the
// AltMount installed together with Media Manager, the key read from it.
// Without either the route answers 503.
func newViewerStreaming(store *postgres.Store, scheduler *indexers.Scheduler, resolveSecret func(string) (string, error), oldBoys *oldboyscredentials.Service) (*acquisition.BrowseService, *acquisition.StreamPreparer) {
	browse := &acquisition.BrowseService{Search: &acquisition.SearchService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: oldBoys}, EnrichDetails: strings.EqualFold(os.Getenv("BROWSE_ENRICH_DETAILS"), "true")}
	if !strings.EqualFold(os.Getenv("STREAMING_NZB_CACHE"), "off") {
		cacheDir := strings.TrimSpace(os.Getenv("STREAMING_NZB_CACHE_DIR"))
		if cacheDir == "" {
			cacheDir = "/var/lib/media-manager/cache/nzb"
		}
		var err error
		browse.NZBCache, err = acquisition.NewNZBCache(cacheDir, 64<<20, 1<<30, 7*24*time.Hour)
		if err != nil {
			slog.Warn("streaming NZB cache is unavailable; playback will use guarded direct grabs")
		}
	}
	preparer := &acquisition.StreamPreparer{Browse: browse, APIKey: optionalSecret("ALTMOUNT_API_KEY"), BundledKey: true, Category: acquisition.DefaultStreamCategory, Timeout: 100 * time.Second, MediaProbe: mediainfo.NewProbe()}
	return browse, preparer
}

// serveHTTP answers the API (and the website with WEB_ROOT) on LISTEN_ADDR,
// starts the built-in Stremio addon on its own listener, and shuts both down
// on SIGINT or SIGTERM.
func serveHTTP(api *httpapi.Server, ownerToken, playerToken string, secrets stremio.Secrets, backends stremioBackends, stremioInfo *httpapi.StremioAddon, stopWorker context.CancelFunc) error {
	address := os.Getenv("LISTEN_ADDR")
	if address == "" {
		address = "0.0.0.0:8080"
	}
	handler := api.Handler()
	// WEB_ROOT serves the website from this process too, so a one-service
	// install (the Cosmos market app) needs only one address.
	if webRoot := strings.TrimSpace(os.Getenv("WEB_ROOT")); webRoot != "" {
		handler = webui.New(webRoot, handler)
		slog.Info("serving the website", "root", webRoot)
	}
	server := &http.Server{Addr: address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 1 << 20}
	addonContext, stopAddon := context.WithCancel(context.Background())
	waitAddon := func() {}
	// The built-in Stremio/Nuvio addon calls the API handler in-process.
	if addon, wait, err := startStremioAddon(addonContext, api.Handler(), ownerToken, playerToken, secrets, backends, stremioInfo); addon != nil {
		api.SetStremio(addon)
		if err := api.ApplySavedStreamingSettings(context.Background()); err != nil {
			slog.Warn("saved streaming settings were not applied", "error", err)
		}
		waitAddon = wait
	} else if err != nil {
		// A broken addon setting must not stop Media Manager; the website
		// shows why the addon is off.
		slog.Error("the Stremio addon could not start", "error", err)
		stremioInfo.Error = err.Error()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(stop)
	exiting := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-stop:
			stopAddon()
			stopWorker()
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer shutdownCancel()
			_ = server.Shutdown(shutdownCtx)
			waitAddon()
		case <-exiting:
			stopAddon()
			waitAddon()
		}
	}()
	slog.Info("media manager API listening", "address", address, "version", version)
	serveErr := server.ListenAndServe()
	close(exiting)
	<-shutdownDone
	if !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return nil
}
