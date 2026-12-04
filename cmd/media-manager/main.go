package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/adapters/mdblist"
	metadataproviders "github.com/media-manager/media-manager/internal/adapters/metadataproviders"
	seerradapter "github.com/media-manager/media-manager/internal/adapters/seerr"
	"github.com/media-manager/media-manager/internal/adoptionexec"
	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/commissioning"
	"github.com/media-manager/media-manager/internal/httpapi"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/intake"
	"github.com/media-manager/media-manager/internal/integrationsecrets"
	"github.com/media-manager/media-manager/internal/mcpserver"
	"github.com/media-manager/media-manager/internal/mediainfo"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/notifications"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/platform"
	"github.com/media-manager/media-manager/internal/plexaccess"
	"github.com/media-manager/media-manager/internal/plexlogin"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/publication"
	"github.com/media-manager/media-manager/internal/quicksetup"
	"github.com/media-manager/media-manager/internal/recycle"
	"github.com/media-manager/media-manager/internal/webui"
)

var version = "development"
var commit = "unknown"

// altMountResumeBatch is how many failed AltMount imports waiting at owner
// attention are handed to the automatic retry per five-minute sweep.
const altMountResumeBatch = 10

// outboxHistoryBatchesPerRun bounds one hourly outbox history cleanup (each
// batch removes at most a few thousand events), so a large backlog is worked
// off over a few hours instead of in one long run.
const outboxHistoryBatchesPerRun = 50

// resumeAttention hands work that stopped at owner attention for a reason
// the worker can now resolve itself back to the automatic flow: rounds with
// no untried release left wait for a new one, releases media-info could not
// inspect are set aside, and timed-out Plex confirmations are asked again.
func resumeAttention(ctx context.Context, store *postgres.Store) {
	_, _ = store.ResumeRoundDeadEnds(ctx, time.Now().UTC(), altMountResumeBatch)
	_, _ = store.ResumeInspectionFailures(ctx, time.Now().UTC(), altMountResumeBatch)
	_, _ = store.AutoReconfirmTimedOutPlex(ctx, time.Now().UTC(), altMountResumeBatch)
}

func main() {
	if err := run(); err != nil {
		slog.Error("media manager stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if command == "version" {
		fmt.Printf("Media Manager %s (%s)\n", version, commit)
		return nil
	}
	if command == "healthcheck" {
		endpoint := os.Getenv("HEALTHCHECK_URL")
		if endpoint == "" {
			endpoint = "http://127.0.0.1:8080/health/live"
		}
		client := &http.Client{Timeout: 3 * time.Second}
		response, requestErr := client.Get(endpoint)
		if requestErr != nil {
			return requestErr
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("health endpoint returned HTTP %d", response.StatusCode)
		}
		return nil
	}
	if command == "backup-decrypt" {
		return decryptBackup(os.Args[2:])
	}
	if command == "mcp" {
		// Model Context Protocol over stdio for AI clients. It is an HTTP
		// client of the local API, so every server-side guard still applies.
		// Logs go to stderr; stdout carries only the protocol.
		baseURL := os.Getenv("MEDIA_MANAGER_MCP_URL")
		if baseURL == "" {
			baseURL = "http://127.0.0.1:8080"
		}
		return mcpserver.Run(context.Background(), os.Stdin, os.Stdout, mcpserver.Config{BaseURL: baseURL, Token: optionalSecret("OWNER_TOKEN"), Version: version})
	}
	databaseURL := optionalSecret("DATABASE_URL")
	if databaseURL == "" && optionalSecret("PGHOST") == "" {
		return errors.New("DATABASE_URL or libpq PG* connection variables are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	store, err := postgres.Open(ctx, databaseURL)
	cancel()
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer store.Close()
	limits, err := postgres.ParseAcquisitionLimits(os.Getenv("ACQUISITION_ATTEMPTS_PER_ROUND"), os.Getenv("ACQUISITION_RETAINED_OUTPUT_LIMIT"))
	if err != nil {
		return err
	}
	if err := store.ConfigureAcquisitionLimits(limits); err != nil {
		return err
	}
	if command == "migrate" {
		return postgres.Migrate(context.Background(), store.Pool)
	}
	if command == "prune-observations" {
		return pruneObservations(context.Background(), store, os.Args[2:], os.Stdout, os.Stderr)
	}
	if command != "serve" {
		return fmt.Errorf("unknown command %q", command)
	}
	if strings.EqualFold(os.Getenv("AUTO_MIGRATE"), "true") {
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
	// Secrets entered on the website are stored encrypted; references to
	// environment variables keep working unchanged.
	secretKey := optionalSecret(integrationsecrets.KeyReference)
	if secretKey == "" {
		secretKey = optionalSecret(oldboyscredentials.KeyReference)
	}
	if secretKey == "" {
		// An installer without a key of its own (the Cosmos market) names a
		// private, persistent key file; the key is created there on first start.
		secretKey = ensureGeneratedSecretKey(store)
	}
	var integrationSecrets *integrationsecrets.Service
	if secretKey != "" {
		integrationSecrets, err = integrationsecrets.New(store, secretKey)
		if err != nil {
			return err
		}
	}
	resolveSecret := connectionSecretResolver(integrationSecrets)
	seerrURL, seerrKey := strings.TrimSpace(os.Getenv("SEERR_BASE_URL")), optionalSecret("SEERR_API_KEY")
	seerrInstance, seerrWebhookSecret := strings.TrimSpace(os.Getenv("SEERR_INSTANCE_ID")), optionalSecret("SEERR_WEBHOOK_SECRET")
	seerrValues := []string{seerrURL, seerrKey, seerrInstance, seerrWebhookSecret}
	configuredValues := 0
	for _, value := range seerrValues {
		if value != "" {
			configuredValues++
		}
	}
	if configuredValues != 0 && configuredValues != len(seerrValues) {
		return errors.New("Seerr requires SEERR_BASE_URL, SEERR_API_KEY, SEERR_INSTANCE_ID, and SEERR_WEBHOOK_SECRET together")
	}
	seerrEnabled := configuredValues == len(seerrValues)
	seerrAllowHTTP := strings.EqualFold(os.Getenv("SEERR_ALLOW_HTTP"), "true")
	if configuredValues == 0 {
		// Without SEERR_* settings, Seerr connected on the website is used.
		website, reason := seerrFromWebsite(context.Background(), store, resolveSecret, integrationSecrets)
		if website.enabled {
			seerrURL, seerrKey, seerrInstance, seerrWebhookSecret, seerrAllowHTTP = website.baseURL, website.apiKey, website.instanceID, website.webhookSecret, website.allowHTTP
			seerrEnabled = true
		} else if reason != "" {
			slog.Warn("Seerr intake is off", "reason", reason)
		}
	}
	if seerrEnabled && len(seerrWebhookSecret) < 32 {
		return errors.New("SEERR_WEBHOOK_SECRET must contain at least 32 bytes")
	}
	if seerrEnabled {
		instanceID, parseErr := uuid.Parse(seerrInstance)
		if parseErr != nil {
			return errors.New("SEERR_INSTANCE_ID must be a valid UUID")
		}
		integration, integrationErr := store.Integration(context.Background(), instanceID)
		if integrationErr != nil || integration.Kind != "seerr" || !integration.Enabled {
			return errors.New("SEERR_INSTANCE_ID must reference an enabled Seerr integration")
		}
	}
	var seerrClient *seerradapter.Client
	if seerrEnabled {
		seerrClient, err = seerradapter.New(seerradapter.Config{BaseURL: seerrURL, APIKey: seerrKey, AllowHTTP: seerrAllowHTTP}, nil)
		if err != nil {
			return err
		}
	}
	// TMDB comes from TMDB_ACCESS_TOKEN or from the TMDB connection saved on
	// the website; a token saved there takes effect without a restart.
	tmdbToken := optionalSecret("TMDB_ACCESS_TOKEN")
	if tmdbToken != "" {
		if _, err := metadataproviders.NewTMDB(metadataproviders.TMDBConfig{AccessToken: tmdbToken}, nil); err != nil {
			return err
		}
	}
	tmdbSource := &metadataproviders.TMDBSource{EnvironmentToken: tmdbToken, Resolve: func(ctx context.Context) (string, error) {
		return websiteTMDBToken(ctx, store, resolveSecret)
	}}
	// Without Seerr or TMDB, title search uses Plex's metadata service with
	// the default Plex connection's token.
	plexDiscovery := &metadataproviders.PlexDiscovery{Token: func(ctx context.Context) (string, error) {
		return websitePlexToken(ctx, store, resolveSecret)
	}}
	var tvdbClient *metadataproviders.TVDBClient
	tvdbKey, tvdbPIN := optionalSecret("TVDB_API_KEY"), optionalSecret("TVDB_SUBSCRIBER_PIN")
	if tvdbPIN != "" && tvdbKey == "" {
		return errors.New("TVDB_SUBSCRIBER_PIN requires TVDB_API_KEY")
	}
	if tvdbKey != "" {
		tvdbClient, err = metadataproviders.NewTVDB(metadataproviders.TVDBConfig{APIKey: tvdbKey, SubscriberPIN: tvdbPIN}, nil)
		if err != nil {
			return err
		}
	}
	var simklClient *metadataproviders.SimklClient
	if clientID := optionalSecret("SIMKL_CLIENT_ID"); clientID != "" {
		simklClient, err = metadataproviders.NewSimkl(metadataproviders.SimklConfig{ClientID: clientID, AppName: "Media Manager", AppVersion: version}, nil)
		if err != nil {
			return err
		}
	}
	metadataService := newMetadataService(tmdbSource, tvdbClient, simklClient)
	metadataProviderStates := map[string]string{"tmdb": "not_configured", "tvdb": "not_configured", "simkl": "not_configured", "imdb": "identity_only"}
	if seerrEnabled {
		metadataProviderStates["tmdb"] = "seerr_fallback"
	}
	if tmdbToken != "" {
		metadataProviderStates["tmdb"] = "direct_configured"
	}
	if tvdbClient != nil {
		metadataProviderStates["tvdb"] = "direct_configured"
	}
	if simklClient != nil {
		metadataProviderStates["simkl"], metadataProviderStates["imdb"] = "direct_configured", "via_simkl_when_available"
	}
	// INDEXER_STATED_LIMITS=off ignores the usage counters indexers state in
	// their answers: none is saved and none is applied to a reservation. Media
	// Manager's own reservations, pacing and cooldowns are unaffected.
	if strings.EqualFold(strings.TrimSpace(os.Getenv("INDEXER_STATED_LIMITS")), "off") {
		postgres.IgnoreIndexerStatedLimits()
	}
	scheduler := indexers.NewScheduler(4, store)
	var oldBoysCredentials *oldboyscredentials.Service
	if key := optionalSecret(oldboyscredentials.KeyReference); key != "" {
		oldBoysCredentials, err = oldboyscredentials.New(store, key)
		if err != nil {
			return err
		}
	} else if integrationSecrets != nil {
		// Without a dedicated OldBoys key the server key protects the OldBoys
		// credentials too; each ciphertext stays bound to its own purpose by its
		// associated data. A passphrase-style server key is not a valid OldBoys
		// key, and the OldBoys form then stays unavailable as before.
		if service, keyErr := oldboyscredentials.New(store, secretKey); keyErr == nil {
			oldBoysCredentials = service
		}
	}
	backupDirectory := strings.TrimSpace(os.Getenv("BACKUP_DIRECTORY"))
	if backupDirectory == "" {
		backupDirectory = "/var/lib/media-manager/backups"
	}
	if strings.TrimSpace(os.Getenv(backups.KeyReference)) == "" {
		ensureGeneratedBackupKey(store)
	}
	backupConfigured := optionalSecret(backups.KeyReference) != ""
	backupKeyFile := ""
	if backupConfigured && strings.TrimSpace(os.Getenv(backups.KeyReference)) == "" {
		backupKeyFile = strings.TrimSpace(os.Getenv(backups.KeyFileReference))
	}
	offsitePrefix, err := backups.NormalizeOffsitePrefix(os.Getenv("BACKUP_OFFSITE_PREFIX"))
	if err != nil {
		return fmt.Errorf("off-site backup prefix: %w", err)
	}
	offsite, offsiteKind, err := backups.NewOffsite(backups.OffsiteConfig{
		Kind:   os.Getenv("BACKUP_OFFSITE_KIND"),
		Prefix: offsitePrefix,
		S3: backups.S3Config{
			Endpoint:  strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_ENDPOINT")),
			Region:    strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_REGION")),
			Bucket:    strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_S3_BUCKET")),
			AccessKey: optionalSecret("BACKUP_OFFSITE_S3_ACCESS_KEY"),
			SecretKey: optionalSecret("BACKUP_OFFSITE_S3_SECRET_KEY"),
			AllowHTTP: strings.EqualFold(os.Getenv("BACKUP_OFFSITE_ALLOW_HTTP"), "true"),
		},
		WebDAV: backups.WebDAVConfig{
			URL:       strings.TrimSpace(os.Getenv("BACKUP_OFFSITE_WEBDAV_URL")),
			Username:  optionalSecret("BACKUP_OFFSITE_WEBDAV_USERNAME"),
			Password:  optionalSecret("BACKUP_OFFSITE_WEBDAV_PASSWORD"),
			AllowHTTP: strings.EqualFold(os.Getenv("BACKUP_OFFSITE_ALLOW_HTTP"), "true"),
		},
	})
	if err != nil {
		return fmt.Errorf("off-site backup: %w", err)
	}
	commissionService := &commissioning.NewznabService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret}
	oldBoysCommission := &commissioning.OldBoysService{Store: store, Scheduler: scheduler, Credentials: oldBoysCredentials}
	browseService := &acquisition.BrowseService{Search: &acquisition.SearchService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: oldBoysCredentials}, EnrichDetails: strings.EqualFold(os.Getenv("BROWSE_ENRICH_DETAILS"), "true")}
	if !strings.EqualFold(os.Getenv("STREAMING_NZB_CACHE"), "off") {
		cacheDir := strings.TrimSpace(os.Getenv("STREAMING_NZB_CACHE_DIR"))
		if cacheDir == "" {
			cacheDir = "/var/lib/media-manager/cache/nzb"
		}
		browseService.NZBCache, err = acquisition.NewNZBCache(cacheDir, 64<<20, 1<<30, 7*24*time.Hour)
		if err != nil {
			slog.Warn("streaming NZB cache is unavailable; playback will use guarded direct grabs")
		}
	}
	// Viewer playback preparation needs AltMount's API key: its stream endpoint
	// accepts nothing else. Without the key the route answers 503.
	streamPreparer := &acquisition.StreamPreparer{Browse: browseService, APIKey: optionalSecret("ALTMOUNT_API_KEY"), Category: acquisition.DefaultStreamCategory, Timeout: 100 * time.Second}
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
	api, err := httpapi.New(httpapi.Config{PlayerToken: playerToken, Streaming: browseService, StreamPreparer: streamPreparer, OldBoysCredentials: oldBoysCredentials, CommissionOldBoys: oldBoysCommission.Commission, OwnerToken: ownerToken, SeerrEnabled: seerrEnabled, SeerrWebhookSecret: seerrWebhookSecret, SeerrInstanceID: seerrInstance, Version: version, Commit: commit, MetadataProvider: seerrClient, TMDBDiscovery: tmdbSource, PlexDiscovery: plexDiscovery, StremioAddon: stremioInfo, TMDBChanged: tmdbSource.Invalidate, MetadataEnricher: metadataService, MetadataProviderStates: metadataProviderStates, CommissionNewznab: commissionService.Commission, BackupConfigured: backupConfigured, BackupKeyFile: backupKeyFile, BackupDirectory: backupDirectory, BackupOffsite: offsite, BackupOffsiteKind: offsiteKind, BackupOffsitePrefix: offsitePrefix, ServarrAPIKey: optionalSecret("SERVARR_API_KEY"), IntegrationSecrets: integrationSecrets, ResolveSecret: resolveSecret, PlexLogin: plexLogin, RecommendedSetup: &quicksetup.Service{Store: store, OpenPlex: quicksetup.OpenPlex(resolveSecret)}, PlexAccess: plexaccess.NewService()}, store)
	if err != nil {
		return err
	}
	workerContext, stopWorker := context.WithCancel(context.Background())
	defer stopWorker()
	if backgroundTasksEnabled(os.Getenv("BACKGROUND_TASKS")) {
		handlers := map[string]platform.Handler{}
		searchService := &acquisition.SearchService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: oldBoysCredentials}
		handlers["workflow.search_requested"] = searchService.Handle
		handlers["workflow.discovery_rescan_requested"] = searchService.HandleDiscovery
		retrievalService := &acquisition.RetrievalService{Store: store, Scheduler: scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: oldBoysCredentials}
		handlers["release.retrieve_requested"] = retrievalService.Handle
		mediaInfoProbe := mediainfo.NewProbe()
		altMountReconciler := &acquisition.AltMountReconcileService{Store: store, ResolveSecret: resolveSecret, MediaInfoProbe: mediaInfoProbe}
		altMountReconciler.EpisodeRuntimes = tmdbSource
		handlers["altmount.reconcile_requested"] = altMountReconciler.Handle
		handlers["altmount.output_reverify_requested"] = altMountReconciler.HandleRetainedOutputReverification
		handlers["altmount.movie_reinspect_requested"] = altMountReconciler.HandleRetainedMovieInspection
		altMountRepair := &acquisition.AltMountRepairService{Store: store, ResolveSecret: resolveSecret}
		handlers["altmount.repair_sweep_requested"] = altMountRepair.HandleSweep
		publicationService := &publication.Service{Store: store}
		handlers["library.publish_requested"] = publicationService.Handle
		handlers["library.displaced_remove_requested"] = publicationService.HandleDisplacedRemoval
		plexService := &publication.PlexService{Store: store, ResolveSecret: resolveSecret}
		altMountRepair.PlexClientFor = plexService.ClientFor
		altMountRepair.Metadata = metadataService
		if seerrEnabled {
			altMountRepair.Seerr = seerrClient
		}
		handlers["library.unmanaged_broken_remove_requested"] = altMountRepair.HandleUnmanagedRemoval
		handlers["plex.scan_requested"] = plexService.HandleScan
		handlers["plex.confirm_requested"] = plexService.HandleConfirm
		handlers["plex.recycle_refresh_requested"] = plexService.HandleRecycleRefresh
		handlers["plex.folder_refresh_requested"] = plexService.HandleFolderRefresh
		handlers["media.relocation_resume_requested"] = store.ResumeMediaRelocation
		handlers["plex.displaced_refresh_requested"] = plexService.HandleDisplacedRefresh
		handlers["plex.adopted_restore_confirm_requested"] = plexService.HandleAdoptedRestoreConfirm
		adoptionService := &adoptionexec.Service{Store: store, MediaInfoProbe: mediaInfoProbe, PlexClientFor: func(integration postgres.Integration) (adoptionexec.PlexClient, error) {
			return plexService.ClientFor(integration)
		}}
		handlers["adoption.execute_requested"] = adoptionService.HandleExecute
		handlers["adoption.plex_confirm_requested"] = adoptionService.HandlePlexConfirm
		recycleService := &recycle.Service{Store: store}
		handlers["recycle.move_requested"] = recycleService.HandleMove
		handlers["recycle.restore_requested"] = recycleService.HandleRestore
		handlers["recycle.purge_requested"] = recycleService.HandlePurge
		handlers["workflow.transitioned"] = func(context.Context, postgres.OutboxEvent) error { return nil }
		notificationService := &notifications.Service{Store: store, ResolveSecret: resolveSecret}
		handlers["notification.deliver_requested"] = notificationService.Handle
		backupService := &backups.Service{Store: store, Directory: backupDirectory, ResolveSecret: requiredSecret, Offsite: offsite, OffsitePrefix: offsitePrefix}
		handlers["backup.create_requested"] = backupService.Handle
		handlers["backup.offsite_requested"] = backupService.HandleOffsite
		// Followed MDBList lists are read on their own lane: a read only calls
		// mdblist.com and TMDB and queues searches, so it never holds up the
		// main worker that keeps indexer pacing.
		mdbListClient, err := mdblist.New("", nil)
		if err != nil {
			return err
		}
		importListService := &intake.ImportListService{Store: store, Lists: mdbListClient, MetadataEnricher: metadataService, PlexTitles: intake.PlexTitlesFromRoots(store, plexService.ClientFor), Discovery: func(ctx context.Context) (metadataservice.DiscoveryProvider, bool) {
			if seerrClient != nil {
				return seerrClient, true
			}
			if tmdbSource.Configured(ctx) {
				return tmdbSource, true
			}
			if plexDiscovery.Configured(ctx) {
				return plexDiscovery, true
			}
			return nil, false
		}}
		handlers["import_list.sync_requested"] = importListService.Handle
		if seerrEnabled {
			service := &intake.SeerrService{Client: seerrClient, Store: store, InstanceID: seerrInstance, MetadataEnricher: metadataService}
			handlers["seerr.reconcile"] = service.Handle
			statusService := &intake.SeerrStatusService{Client: seerrClient, Store: store, InstanceID: seerrInstance}
			handlers["seerr.status_sync_requested"] = statusService.Handle
		}
		// A backup dumps and restores the database into an isolated copy, which
		// can take far longer than any other handler. It works on its own files
		// and its own database, so it runs in a lane of its own, one at a time,
		// and searches, publishing and repairs carry on meanwhile. Every other
		// event stays on the single main worker, which keeps indexer pacing.
		backupEvents := []string{"backup.create_requested", "backup.offsite_requested"}
		listEvents := []string{"import_list.sync_requested"}
		// The repair sweep reads AltMount's whole corrupted list and asks Plex
		// about files outside Media Manager; a hanging Plex must not stop
		// searches, downloads and publication, so it runs in its own lane.
		repairSweepEvents := []string{"altmount.repair_sweep_requested"}
		handlerLimits := map[string]time.Duration{"backup.create_requested": 3 * time.Hour, "backup.offsite_requested": 3 * time.Hour, "import_list.sync_requested": 3 * time.Hour}
		lanes := []*platform.Worker{
			{Store: store, Owner: workerOwner(), Handlers: handlers, Limits: handlerLimits, Lane: postgres.OutboxLane{Except: append(append(append([]string{}, backupEvents...), listEvents...), repairSweepEvents...)}},
			{Store: store, Owner: workerOwner() + "-backup", Handlers: handlers, Limits: handlerLimits, PollInterval: 10 * time.Second, Lane: postgres.OutboxLane{Only: backupEvents}},
			{Store: store, Owner: workerOwner() + "-lists", Handlers: handlers, Limits: handlerLimits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: listEvents}},
			{Store: store, Owner: workerOwner() + "-repairs", Handlers: handlers, Limits: handlerLimits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: repairSweepEvents}},
		}
		for _, worker := range lanes {
			go func() {
				if workerErr := worker.Run(workerContext); workerErr != nil && !errors.Is(workerErr, context.Canceled) {
					slog.Error("outbox worker stopped", "error", workerErr)
				}
			}()
		}
		if !strings.EqualFold(strings.TrimSpace(os.Getenv("FEED_WATCH")), "off") {
			// Reads each indexer's newest uploads and brings the search of
			// matching waiting titles forward. FEED_WATCH=off leaves only the
			// scheduled searches. With FEED_OPEN_ROUNDS on (the default) the
			// watcher also opens the next round of a used-up title once a new
			// upload or its own rescan found an eligible release, at most once a
			// day per title; FEED_OPEN_ROUNDS=off keeps every new round the
			// owner's action.
			openRounds := !strings.EqualFold(strings.TrimSpace(os.Getenv("FEED_OPEN_ROUNDS")), "off")
			// FEED_SPLIT=off reads every indexer's newest uploads with the one
			// ordinary request again, also where a movie and a series request
			// carry more (newznab.FeedStreams).
			var feedStreams acquisition.FeedStreamDecision
			if strings.EqualFold(strings.TrimSpace(os.Getenv("FEED_SPLIT")), "off") {
				feedStreams = acquisition.SingleFeedRequest
			}
			go (&acquisition.FeedWatcher{Search: searchService, OpenRounds: openRounds, Streams: feedStreams}).Run(workerContext)
		}
		go func() {
			_, _ = store.PlanDueRecyclePurges(workerContext, time.Now().UTC(), 100)
			_ = store.DeleteExpiredSearchPartialRetries(workerContext, time.Now().UTC())
			_, _ = store.DeleteExpiredSeasonResponses(workerContext, time.Now().UTC().Add(-24*time.Hour))
			_, _ = store.DeleteExpiredRecentSearchAnswers(workerContext, time.Now().UTC().Add(-24*time.Hour))
			_, _ = store.DeleteCompletedOutboxHistory(workerContext, time.Now().UTC().Add(-postgres.OutboxHistoryRetention), outboxHistoryBatchesPerRun)
			_, _ = store.RequeueSeerrNeedsConfiguration(workerContext, time.Now().UTC())
			_, _ = store.QueueAltMountRepairSweeps(workerContext, time.Now().UTC())
			_, _ = store.QueueDueImportListSyncs(workerContext, time.Now().UTC())
			_, _ = store.ResumeAltMountAttention(workerContext, time.Now().UTC(), altMountResumeBatch)
			resumeAttention(workerContext, store)
			if seerrEnabled {
				_, _ = store.QueueActiveSeerrPolls(workerContext, seerrInstance, time.Now().UTC(), 25)
				_, _ = store.QueueConfirmedSeerrStatusSyncs(workerContext, seerrInstance, time.Now().UTC(), 25)
			}
			purgeTicker := time.NewTicker(time.Hour)
			seerrTicker := time.NewTicker(5 * time.Minute)
			repairTicker := time.NewTicker(30 * time.Minute)
			defer purgeTicker.Stop()
			defer seerrTicker.Stop()
			defer repairTicker.Stop()
			for {
				select {
				case <-purgeTicker.C:
					_, _ = store.PlanDueRecyclePurges(workerContext, time.Now().UTC(), 100)
					_ = store.DeleteExpiredSearchPartialRetries(workerContext, time.Now().UTC())
					_, _ = store.DeleteExpiredSeasonResponses(workerContext, time.Now().UTC().Add(-24*time.Hour))
					_, _ = store.DeleteExpiredRecentSearchAnswers(workerContext, time.Now().UTC().Add(-24*time.Hour))
					// Superseded, completed queue events older than a week; at most
					// a bounded number of small batches per hour.
					_, _ = store.DeleteCompletedOutboxHistory(workerContext, time.Now().UTC().Add(-postgres.OutboxHistoryRetention), outboxHistoryBatchesPerRun)
				case <-repairTicker.C:
					// AltMount marks files whose Usenet articles disappeared as
					// corrupted; Media Manager acquires their replacement itself.
					_, _ = store.QueueAltMountRepairSweeps(workerContext, time.Now().UTC())
				case <-seerrTicker.C:
					// Followed lists are due every few hours; checking which are
					// due is a cheap database query.
					_, _ = store.QueueDueImportListSyncs(workerContext, time.Now().UTC())
					// Failed AltMount imports that stopped at owner attention are
					// handed to the automatic retry, a few at a time.
					_, _ = store.ResumeAltMountAttention(workerContext, time.Now().UTC(), altMountResumeBatch)
					resumeAttention(workerContext, store)
					_, _ = store.RequeueSeerrNeedsConfiguration(workerContext, time.Now().UTC())
					if seerrEnabled {
						_, _ = store.QueueActiveSeerrPolls(workerContext, seerrInstance, time.Now().UTC(), 25)
						_, _ = store.QueueConfirmedSeerrStatusSyncs(workerContext, seerrInstance, time.Now().UTC(), 25)
					}
				case <-workerContext.Done():
					return
				}
			}
		}()
	} else {
		slog.Info("background tasks disabled; serving library and viewer playback only")
	}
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
	defer stopAddon()
	// The built-in Stremio/Nuvio addon (STREMIO_ADDON_TOKEN) calls the API
	// handler in-process.
	if addon, err := startStremioAddon(addonContext, api.Handler(), ownerToken, playerToken, stremioInfo); addon != nil {
		api.SetStremio(addon)
	} else if err != nil {
		// A broken addon setting must not stop Media Manager; the website
		// shows why the addon is off.
		slog.Error("the Stremio addon could not start", "error", err)
		stremioInfo.Error = err.Error()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		stopAddon()
		stopWorker()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	slog.Info("media manager API listening", "address", address, "version", version)
	err = server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// backgroundTasksEnabled permits API-only playback without starting queue
// workers, import-list syncing, feed reads, automatic repairs or cleanup.
func backgroundTasksEnabled(value string) bool {
	return !strings.EqualFold(strings.TrimSpace(value), "off")
}

// connectionSecretResolver resolves a connection's secret reference: a key
// saved on the website, or an environment variable. A connection's secret is
// sent to the connection's own address, so the server's own credentials are
// never resolved for one.
func connectionSecretResolver(integrationSecrets *integrationsecrets.Service) func(string) (string, error) {
	return func(reference string) (string, error) {
		if integrationsecrets.IsReference(reference) {
			resolveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return integrationSecrets.Resolve(resolveCtx, reference)
		}
		if postgres.ServerOnlySecretReference(reference) {
			return "", fmt.Errorf("%s is a server credential and cannot be a connection secret", reference)
		}
		return requiredSecret(reference)
	}
}

func requiredSecret(name string) (string, error) {
	value := optionalSecret(name)
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return strings.TrimSpace(value), nil
}

func decryptBackup(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: media-manager backup-decrypt <encrypted.mmbak> <output.dump>")
	}
	keyText := optionalSecret(backups.KeyReference)
	if keyText == "" {
		return errors.New("BACKUP_ENCRYPTION_KEY is required")
	}
	key, err := backups.ParseKey(keyText)
	if err != nil {
		return err
	}
	inputPath, outputPath := args[0], args[1]
	inputInfo, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("stat encrypted backup: %w", err)
	}
	if outputInfo, statErr := os.Stat(outputPath); statErr == nil && os.SameFile(inputInfo, outputInfo) {
		return errors.New("encrypted input and decrypted output must be different files")
	}
	source, err := os.Open(inputPath)
	if err != nil {
		return fmt.Errorf("open encrypted backup: %w", err)
	}
	defer source.Close()
	// Decrypt to a same-directory temporary file and rename only after the
	// authenticated stream and sync complete. A tampered/truncated backup must
	// not leave a partially plaintext dump at the requested path.
	temporary, err := os.CreateTemp(filepath.Dir(outputPath), ".media-manager-backup-*.dump")
	if err != nil {
		return fmt.Errorf("create temporary decrypted dump: %w", err)
	}
	temporaryPath := temporary.Name()
	removeTemporary := true
	defer func() {
		if removeTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("secure temporary decrypted dump: %w", err)
	}
	decryptErr := backups.Decrypt(temporary, source, key)
	syncErr := temporary.Sync()
	closeErr := temporary.Close()
	if decryptErr != nil {
		return fmt.Errorf("decrypt backup: %w", decryptErr)
	}
	if syncErr != nil {
		return fmt.Errorf("sync decrypted dump: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close decrypted dump: %w", closeErr)
	}
	if err := os.Rename(temporaryPath, outputPath); err != nil {
		return fmt.Errorf("publish decrypted dump: %w", err)
	}
	removeTemporary = false
	return nil
}

// ensureGeneratedBackupKey creates the backup key at BACKUP_ENCRYPTION_KEY_FILE
// on first start. A problem is logged and leaves backups off (the Backup page
// says so); a lost key is never silently replaced.
func ensureGeneratedBackupKey(store *postgres.Store) {
	path := strings.TrimSpace(os.Getenv(backups.KeyFileReference))
	if path == "" {
		return
	}
	_, created, err := backups.EnsureKeyFile(path, func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return store.BackupsExist(ctx)
	})
	switch {
	case err != nil:
		slog.Error("backups are off: the backup key file could not be used", "file", path, "error", err)
	case created:
		slog.Warn("created a new backup key; copy it somewhere safe, backups cannot be restored without it", "file", path)
	}
}

// ensureGeneratedSecretKey returns the key from SECRET_ENCRYPTION_KEY_FILE,
// creating it on first start. A problem with the file is logged and leaves
// website secret storage off (the Connections page says so) rather than
// stopping the server, and a lost key is never silently replaced.
func ensureGeneratedSecretKey(store *postgres.Store) string {
	path := strings.TrimSpace(os.Getenv(integrationsecrets.KeyFileReference))
	if path == "" {
		return ""
	}
	key, created, err := integrationsecrets.EnsureKeyFile(path, func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return store.SealedSecretsExist(ctx)
	})
	if err != nil {
		slog.Error("website secret storage is off", "reason", err.Error(), "key_file", path)
		return ""
	}
	if created {
		slog.Info("created the secret encryption key", "key_file", path)
	}
	return key
}

func optionalSecret(name string) string {
	if file := strings.TrimSpace(os.Getenv(name + "_FILE")); file != "" {
		body, err := os.ReadFile(file)
		if err == nil {
			return strings.TrimSpace(string(body))
		}
	}
	return strings.TrimSpace(os.Getenv(name))
}

func workerOwner() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "media-manager"
	}
	return fmt.Sprintf("%s-%d", hostname, os.Getpid())
}

// newMetadataService wires only the direct metadata providers that are
// configured. An unconfigured provider stays a nil interface: storing a nil
// client pointer would make the interface non-nil, so enrichment would call
// Lookup on a nil client and crash the worker.
// websiteTMDBToken returns the token of the enabled TMDB connection saved on
// the website (the default one when several exist), or "" when there is none.
func websiteTMDBToken(ctx context.Context, store *postgres.Store, resolveSecret func(string) (string, error)) (string, error) {
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return "", err
	}
	var chosen *postgres.Integration
	for index := range integrations {
		integration := &integrations[index]
		if integration.Kind != "tmdb" || !integration.Enabled || strings.TrimSpace(integration.SecretRef) == "" {
			continue
		}
		if chosen == nil || integration.Default && !chosen.Default {
			chosen = integration
		}
	}
	if chosen == nil {
		return "", nil
	}
	return resolveSecret(chosen.SecretRef)
}

// websitePlexToken returns the token of the enabled default Plex connection
// (or the only enabled one), or "" when there is none.
func websitePlexToken(ctx context.Context, store *postgres.Store, resolveSecret func(string) (string, error)) (string, error) {
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return "", err
	}
	var chosen *postgres.Integration
	for index := range integrations {
		integration := &integrations[index]
		if integration.Kind != "plex" || !integration.Enabled || strings.TrimSpace(integration.SecretRef) == "" {
			continue
		}
		if chosen == nil || integration.Default && !chosen.Default {
			chosen = integration
		}
	}
	if chosen == nil {
		return "", nil
	}
	return resolveSecret(chosen.SecretRef)
}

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

// playerTokenFrom validates the optional PLAYER_TOKEN: the narrow credential a
// playback client uses instead of the owner token.
func playerTokenFrom(value, ownerToken string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len(value) < 32 {
		return "", errors.New("PLAYER_TOKEN must contain at least 32 characters")
	}
	if value == strings.TrimSpace(ownerToken) {
		return "", errors.New("PLAYER_TOKEN must differ from OWNER_TOKEN")
	}
	return value, nil
}
