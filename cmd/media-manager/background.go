package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/adapters/mdblist"
	"github.com/media-manager/media-manager/internal/adapters/seerr"
	"github.com/media-manager/media-manager/internal/adoptionexec"
	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/intake"
	"github.com/media-manager/media-manager/internal/mediainfo"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/notices"
	"github.com/media-manager/media-manager/internal/notifications"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/ownerdigest"
	"github.com/media-manager/media-manager/internal/platform"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/publication"
	"github.com/media-manager/media-manager/internal/recycle"
)

// altMountResumeBatch is how many failed AltMount imports waiting at owner
// attention are handed to the automatic retry per five-minute sweep.
const altMountResumeBatch = 10

// outboxHistoryBatchesPerRun bounds one hourly outbox history cleanup (each
// batch removes at most a few thousand events), so a large backlog is worked
// off over a few hours instead of in one long run.
const outboxHistoryBatchesPerRun = 50

// background is what the queue workers and periodic jobs need.
type background struct {
	Store              *postgres.Store
	Scheduler          *indexers.Scheduler
	ResolveSecret      func(string) (string, error)
	OldBoysCredentials *oldboyscredentials.Service
	Metadata           metadataSetup
	Seerr              seerrSettings
	Backup             backupSettings
}

// backgroundMode controls which independent background lanes run in this process.
// Core runs restore-verified backups, notification deliveries and expired-state
// DB cleanup; Acquisition runs the Plex/download queue, feed watcher, import
// lists, Seerr polls, repairs and recycle purges.
type backgroundMode struct {
	Acquisition bool
	Core        bool
}

var (
	backupLaneEvents       = []string{"backup.create_requested", "backup.offsite_requested"}
	notificationLaneEvents = []string{"notification.deliver_requested"}
	listLaneEvents         = []string{"import_list.sync_requested"}
	repairSweepLaneEvents  = []string{"altmount.repair_sweep_requested"}
)

func acquisitionLaneExceptEvents() []string {
	except := make([]string, 0, len(backupLaneEvents)+len(notificationLaneEvents)+len(listLaneEvents)+len(repairSweepLaneEvents))
	except = append(except, backupLaneEvents...)
	except = append(except, notificationLaneEvents...)
	except = append(except, listLaneEvents...)
	except = append(except, repairSweepLaneEvents...)
	return except
}

// startBackground starts the enabled outbox worker lanes and periodic jobs
// until ctx ends. The returned wait function blocks until the background
// goroutines drain (bounded by 15 seconds) so the database pool stays open for
// final acks.
func startBackground(ctx context.Context, deps background, mode backgroundMode) (func(), error) {
	if !mode.Acquisition && !mode.Core {
		return func() {}, nil
	}
	limits := map[string]time.Duration{"backup.create_requested": 3 * time.Hour, "backup.offsite_requested": 3 * time.Hour, "import_list.sync_requested": 3 * time.Hour}
	store := deps.Store
	var lanes []*platform.Worker
	var searchService *acquisition.SearchService

	if mode.Core {
		coreHandlers := coreOutboxHandlers(deps)
		// A backup dumps and restores the database into an isolated copy, which
		// can take far longer than any other handler. It works on its own files
		// and its own database, so it runs in a lane of its own, one at a time.
		lanes = append(lanes,
			&platform.Worker{Store: store, Owner: workerOwner() + "-backup", Handlers: coreHandlers, Limits: limits, PollInterval: 10 * time.Second, Lane: postgres.OutboxLane{Only: backupLaneEvents}},
			&platform.Worker{Store: store, Owner: workerOwner() + "-notifications", Handlers: coreHandlers, Limits: limits, PollInterval: 10 * time.Second, Lane: postgres.OutboxLane{Only: notificationLaneEvents}},
		)
	}
	if mode.Acquisition {
		handlers, builtSearch, err := outboxHandlers(deps)
		if err != nil {
			return nil, err
		}
		searchService = builtSearch
		// Every other event stays on the single main worker, which keeps indexer
		// pacing. Followed lists and the AltMount repair sweep run on own lanes
		// so a hanging MDBList or Plex never stalls searches or publication.
		lanes = append(lanes,
			&platform.Worker{Store: store, Owner: workerOwner(), Handlers: handlers, Limits: limits, Lane: postgres.OutboxLane{Except: acquisitionLaneExceptEvents()}},
			&platform.Worker{Store: store, Owner: workerOwner() + "-lists", Handlers: handlers, Limits: limits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: listLaneEvents}},
			&platform.Worker{Store: store, Owner: workerOwner() + "-repairs", Handlers: handlers, Limits: limits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: repairSweepLaneEvents}},
		)
	}

	var wg sync.WaitGroup
	for _, worker := range lanes {
		wg.Add(1)
		go func(w *platform.Worker) {
			defer wg.Done()
			if err := w.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("outbox worker stopped", "error", err)
			}
		}(worker)
	}
	if mode.Acquisition && !strings.EqualFold(strings.TrimSpace(os.Getenv("FEED_WATCH")), "off") {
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
		wg.Add(1)
		go func() {
			defer wg.Done()
			(&acquisition.FeedWatcher{Search: searchService, OpenRounds: openRounds, Streams: feedStreams}).Run(ctx)
		}()
	}
	if mode.Core {
		wg.Add(1)
		go func() {
			defer wg.Done()
			maintainCore(ctx, store, newBackupSchedule(store, deps.Backup))
		}()
	}
	if mode.Acquisition {
		wg.Add(1)
		go func() {
			defer wg.Done()
			maintainAcquisition(ctx, store, deps.Seerr)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		noticeService := notices.NewService(notices.Config{
			Store: store, BackupConfigured: deps.Backup.Configured,
			BackupDirectory: deps.Backup.Directory, ResolveSecret: acquisition.SecretResolver(deps.ResolveSecret),
		})
		maintainNotices(ctx, noticeService)
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		maintainOwnerDigest(ctx, ownerdigest.NewService(store))
	}()
	wait := func() {
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			slog.Warn("background workers did not finish within shutdown grace")
		}
	}
	return wait, nil
}

// coreOutboxHandlers maps only the core platform events that run independently
// of acquisition and Plex workflows (backups and notification deliveries).
func coreOutboxHandlers(deps background) map[string]platform.Handler {
	notificationService := &notifications.Service{Store: deps.Store, ResolveSecret: deps.ResolveSecret}
	backupService := &backups.Service{Store: deps.Store, Directory: deps.Backup.Directory, ResolveSecret: requiredSecret, Offsite: deps.Backup.Offsite, OffsitePrefix: deps.Backup.OffsitePrefix}
	return map[string]platform.Handler{
		"notification.deliver_requested": notificationService.Handle,
		"backup.create_requested":        backupService.Handle,
		"backup.offsite_requested":       backupService.HandleOffsite,
	}
}

// outboxHandlers maps every outbox event to the service that handles it.
func outboxHandlers(deps background) (map[string]platform.Handler, *acquisition.SearchService, error) {
	store, resolveSecret, metadata := deps.Store, deps.ResolveSecret, deps.Metadata
	handlers := map[string]platform.Handler{}
	searchService := &acquisition.SearchService{Store: store, Scheduler: deps.Scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: deps.OldBoysCredentials}
	handlers["workflow.search_requested"] = searchService.Handle
	handlers["workflow.discovery_rescan_requested"] = searchService.HandleDiscovery
	retrievalService := &acquisition.RetrievalService{Store: store, Scheduler: deps.Scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: deps.OldBoysCredentials}
	handlers["release.retrieve_requested"] = retrievalService.Handle
	mediaInfoProbe := mediainfo.NewProbe()
	altMountReconciler := &acquisition.AltMountReconcileService{Store: store, ResolveSecret: resolveSecret, MediaInfoProbe: mediaInfoProbe, EpisodeRuntimes: metadata.TMDB}
	handlers["altmount.reconcile_requested"] = altMountReconciler.Handle
	handlers["altmount.output_reverify_requested"] = altMountReconciler.HandleRetainedOutputReverification
	handlers["altmount.movie_reinspect_requested"] = altMountReconciler.HandleRetainedMovieInspection
	publicationService := &publication.Service{Store: store}
	handlers["library.publish_requested"] = publicationService.Handle
	handlers["library.displaced_remove_requested"] = publicationService.HandleDisplacedRemoval
	plexService := &publication.PlexService{Store: store, ResolveSecret: resolveSecret}
	altMountRepair := &acquisition.AltMountRepairService{Store: store, ResolveSecret: resolveSecret, PlexClientFor: plexService.ClientFor, Metadata: metadata.Service}
	if deps.Seerr.Enabled && deps.Seerr.Client != nil {
		altMountRepair.Seerr = deps.Seerr.Client
	} else {
		altMountRepair.Seerr = fallbackRepairMetadata{tmdb: metadata.TMDB, plex: metadata.Plex}
	}
	handlers["altmount.repair_sweep_requested"] = altMountRepair.HandleSweep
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
	// Followed MDBList lists are read on their own lane: a read only calls
	// mdblist.com and TMDB and queues searches, so it never holds up the
	// main worker that keeps indexer pacing.
	mdbListClient, err := mdblist.New("", nil)
	if err != nil {
		return nil, nil, err
	}
	importListService := &intake.ImportListService{Store: store, Lists: mdbListClient, MetadataEnricher: metadata.Service, PlexTitles: intake.PlexTitlesFromRoots(store, plexService.ClientFor), Discovery: func(ctx context.Context) (metadataservice.DiscoveryProvider, bool) {
		if deps.Seerr.Client != nil {
			return deps.Seerr.Client, true
		}
		if metadata.TMDB.Configured(ctx) {
			return metadata.TMDB, true
		}
		if metadata.Plex.Configured(ctx) {
			return metadata.Plex, true
		}
		return nil, false
	}}
	handlers["import_list.sync_requested"] = importListService.Handle
	if deps.Seerr.Enabled {
		service := &intake.SeerrService{Client: deps.Seerr.Client, Store: store, InstanceID: deps.Seerr.InstanceID, MetadataEnricher: metadata.Service}
		handlers["seerr.reconcile"] = service.Handle
		statusService := &intake.SeerrStatusService{Client: deps.Seerr.Client, Store: store, InstanceID: deps.Seerr.InstanceID}
		handlers["seerr.status_sync_requested"] = statusService.Handle
	}
	return handlers, searchService, nil
}

// maintainCore runs the core hourly maintenance that stays safe during
// streaming-only operation: expired search/outbox DB cleanup and automatic
// restore-verified backups.
func maintainCore(ctx context.Context, store *postgres.Store, backups backupSchedule) {
	cleanExpiredState(ctx, store)
	backups.run(ctx, time.Now().UTC())
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			cleanExpiredState(ctx, store)
			backups.run(ctx, time.Now().UTC())
		case <-ctx.Done():
			return
		}
	}
}

// maintainAcquisition runs the periodic acquisition and Plex jobs once at start
// and then on their schedule: recycle purges hourly, AltMount repair sweeps
// every 30 minutes, and quick queueing checks (lists, attention, Seerr) every
// five minutes.
func maintainAcquisition(ctx context.Context, store *postgres.Store, seerr seerrSettings) {
	planRecyclePurges(ctx, store)
	_, err := store.QueueAltMountRepairSweeps(ctx, time.Now().UTC())
	logPeriodicError("queue_altmount_repair_sweeps", err)
	frequentChecks(ctx, store, seerr)
	purgeTicker := time.NewTicker(time.Hour)
	seerrTicker := time.NewTicker(5 * time.Minute)
	repairTicker := time.NewTicker(30 * time.Minute)
	defer purgeTicker.Stop()
	defer seerrTicker.Stop()
	defer repairTicker.Stop()
	for {
		select {
		case <-purgeTicker.C:
			planRecyclePurges(ctx, store)
		case <-repairTicker.C:
			// AltMount marks files whose Usenet articles disappeared as
			// corrupted; Media Manager acquires their replacement itself.
			_, err := store.QueueAltMountRepairSweeps(ctx, time.Now().UTC())
			logPeriodicError("queue_altmount_repair_sweeps", err)
		case <-seerrTicker.C:
			frequentChecks(ctx, store, seerr)
		case <-ctx.Done():
			return
		}
	}
}

func planRecyclePurges(ctx context.Context, store *postgres.Store) {
	_, err := store.PlanDueRecyclePurges(ctx, time.Now().UTC(), 100)
	logPeriodicError("plan_due_recycle_purges", err)
}

// cleanExpiredState deletes expired search state and, in bounded batches,
// superseded queue events older than a week without touching media files.
func cleanExpiredState(ctx context.Context, store *postgres.Store) {
	now := time.Now().UTC()
	logPeriodicError("delete_expired_search_partial_retries", store.DeleteExpiredSearchPartialRetries(ctx, now))
	_, err := store.DeleteExpiredSeasonResponses(ctx, now.Add(-24*time.Hour))
	logPeriodicError("delete_expired_season_responses", err)
	_, err = store.DeleteExpiredRecentSearchAnswers(ctx, now.Add(-24*time.Hour))
	logPeriodicError("delete_expired_recent_search_answers", err)
	_, err = store.DeleteCompletedOutboxHistory(ctx, now.Add(-postgres.OutboxHistoryRetention), outboxHistoryBatchesPerRun)
	logPeriodicError("delete_completed_outbox_history", err)
}

// frequentChecks queues the cheap periodic work: followed lists that are
// due, failed AltMount imports and other owner attention the worker can now
// resolve itself, Seerr requests waiting for configuration and Seerr polls.
func frequentChecks(ctx context.Context, store *postgres.Store, seerr seerrSettings) {
	now := time.Now().UTC()
	_, err := store.QueueDueImportListSyncs(ctx, now)
	logPeriodicError("queue_due_import_list_syncs", err)
	_, err = store.ResumeAltMountAttention(ctx, now, altMountResumeBatch)
	logPeriodicError("resume_altmount_attention", err)
	resumeAttention(ctx, store)
	_, err = store.RequeueSeerrNeedsConfiguration(ctx, now)
	logPeriodicError("requeue_seerr_needs_configuration", err)
	if seerr.Enabled {
		_, err = store.QueueActiveSeerrPolls(ctx, seerr.InstanceID, now, 25)
		logPeriodicError("queue_active_seerr_polls", err)
		_, err = store.QueueConfirmedSeerrStatusSyncs(ctx, seerr.InstanceID, now, 25)
		logPeriodicError("queue_confirmed_seerr_status_syncs", err)
	}
}

// resumeAttention hands work that stopped at owner attention for a reason
// the worker can now resolve itself back to the automatic flow: rounds with
// no untried release left wait for a new one, releases media-info could not
// inspect are set aside, and timed-out Plex confirmations are asked again.
func resumeAttention(ctx context.Context, store *postgres.Store) {
	_, err := store.ResumeRoundDeadEnds(ctx, time.Now().UTC(), altMountResumeBatch)
	logPeriodicError("resume_round_dead_ends", err)
	_, err = store.ResumeInspectionFailures(ctx, time.Now().UTC(), altMountResumeBatch)
	logPeriodicError("resume_inspection_failures", err)
	_, err = store.AutoReconfirmTimedOutPlex(ctx, time.Now().UTC(), altMountResumeBatch)
	logPeriodicError("auto_reconfirm_timed_out_plex", err)
}

func logPeriodicError(task string, err error) {
	if err == nil || errors.Is(err, context.Canceled) {
		return
	}
	slog.Warn("periodic maintenance task failed", "task", task, "error", err)
}

type fallbackRepairMetadata struct {
	tmdb metadataservice.OptionalDiscovery
	plex metadataservice.OptionalDiscovery
}

func (f fallbackRepairMetadata) provider(ctx context.Context) (metadataservice.DiscoveryProvider, error) {
	if f.tmdb != nil && f.tmdb.Configured(ctx) {
		return f.tmdb, nil
	}
	if f.plex != nil && f.plex.Configured(ctx) {
		return f.plex, nil
	}
	return nil, errors.New("no metadata provider configured for unmanaged repair")
}

func (f fallbackRepairMetadata) Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error) {
	provider, err := f.provider(ctx)
	if err != nil {
		return seerr.Metadata{}, err
	}
	return provider.Metadata(ctx, mediaType, tmdbID)
}

func (f fallbackRepairMetadata) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error) {
	provider, err := f.provider(ctx)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	return provider.SeasonMetadata(ctx, tmdbID, season)
}

// maintainNotices sends owner notices to the configured notification
// destinations. The store's daily dedup makes each notice at most one send
// per day even if several processes run this loop.
func maintainNotices(ctx context.Context, service *notices.Service) {
	send := func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		logPeriodicError("send_owner_notices", service.Send(sendCtx))
	}
	send()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			send()
		case <-ctx.Done():
			return
		}
	}
}

// maintainOwnerDigest sends the owner one plain Danish daily summary of new
// problem reports and self-healing actions, only when there is something new.
// Both the service and the store's daily dedup keep it to one send per day.
func maintainOwnerDigest(ctx context.Context, service *ownerdigest.Service) {
	send := func() {
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		logPeriodicError("send_owner_digest", service.Send(sendCtx))
	}
	send()
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			send()
		case <-ctx.Done():
			return
		}
	}
}
