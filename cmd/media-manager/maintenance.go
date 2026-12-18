package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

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
