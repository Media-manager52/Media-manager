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
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/notices"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/ownerdigest"
	"github.com/media-manager/media-manager/internal/platform"
	"github.com/media-manager/media-manager/internal/postgres"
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
