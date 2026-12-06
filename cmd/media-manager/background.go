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
	"github.com/media-manager/media-manager/internal/notifications"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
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

// startBackground starts the outbox workers (one main lane that keeps
// indexer pacing, and own lanes for backups, followed lists and the repair
// sweep), the feed watcher and the periodic maintenance, until ctx ends.
// The returned wait function blocks until the background goroutines drain
// (bounded by 15 seconds) so the database pool stays open for final acks.
func startBackground(ctx context.Context, deps background) (func(), error) {
	handlers, searchService, err := outboxHandlers(deps)
	if err != nil {
		return nil, err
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
	limits := map[string]time.Duration{"backup.create_requested": 3 * time.Hour, "backup.offsite_requested": 3 * time.Hour, "import_list.sync_requested": 3 * time.Hour}
	store := deps.Store
	lanes := []*platform.Worker{
		{Store: store, Owner: workerOwner(), Handlers: handlers, Limits: limits, Lane: postgres.OutboxLane{Except: append(append(append([]string{}, backupEvents...), listEvents...), repairSweepEvents...)}},
		{Store: store, Owner: workerOwner() + "-backup", Handlers: handlers, Limits: limits, PollInterval: 10 * time.Second, Lane: postgres.OutboxLane{Only: backupEvents}},
		{Store: store, Owner: workerOwner() + "-lists", Handlers: handlers, Limits: limits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: listEvents}},
		{Store: store, Owner: workerOwner() + "-repairs", Handlers: handlers, Limits: limits, PollInterval: 15 * time.Second, Lane: postgres.OutboxLane{Only: repairSweepEvents}},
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
		wg.Add(1)
		go func() {
			defer wg.Done()
			(&acquisition.FeedWatcher{Search: searchService, OpenRounds: openRounds, Streams: feedStreams}).Run(ctx)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		maintain(ctx, store, deps.Seerr, newBackupSchedule(store, deps.Backup))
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
	notificationService := &notifications.Service{Store: store, ResolveSecret: resolveSecret}
	handlers["notification.deliver_requested"] = notificationService.Handle
	backupService := &backups.Service{Store: store, Directory: deps.Backup.Directory, ResolveSecret: requiredSecret, Offsite: deps.Backup.Offsite, OffsitePrefix: deps.Backup.OffsitePrefix}
	handlers["backup.create_requested"] = backupService.Handle
	handlers["backup.offsite_requested"] = backupService.HandleOffsite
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

// maintain runs the periodic jobs once at start and then on their schedule:
// cleanup and the automatic backup check hourly, repair sweeps every 30 minutes, and the quick queueing
// checks (lists, attention, Seerr polls) every five minutes.
func maintain(ctx context.Context, store *postgres.Store, seerr seerrSettings, backups backupSchedule) {
	hourlyCleanup(ctx, store)
	backups.run(ctx, time.Now().UTC())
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
			hourlyCleanup(ctx, store)
			backups.run(ctx, time.Now().UTC())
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

// hourlyCleanup plans due recycle purges and deletes expired search state
// and, in bounded batches, superseded queue events older than a week.
func hourlyCleanup(ctx context.Context, store *postgres.Store) {
	now := time.Now().UTC()
	_, err := store.PlanDueRecyclePurges(ctx, now, 100)
	logPeriodicError("plan_due_recycle_purges", err)
	logPeriodicError("delete_expired_search_partial_retries", store.DeleteExpiredSearchPartialRetries(ctx, now))
	_, err = store.DeleteExpiredSeasonResponses(ctx, now.Add(-24*time.Hour))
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
