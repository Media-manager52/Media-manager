package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/httpapi"
	"github.com/media-manager/media-manager/internal/postgres"
)

// backupSchedule takes the daily automatic backup and keeps the newest seven
// daily and four weekly ones. BACKUP_SCHEDULE=off turns it off; BACKUP_HOUR
// (0-23, UTC, default 3) is the hour it runs; BACKUP_KEEP_DAILY and
// BACKUP_KEEP_WEEKLY change how many are kept. The owner's own backups are
// never deleted, and nothing runs without a backup key.
type backupSchedule struct {
	enabled bool
	hour    int
	daily   int
	weekly  int
	store   *postgres.Store
	service *backups.Service
}

// The schedule's timing: a backup at the chosen hour unless one is younger
// than scheduledGap, at any hour once the newest is older than overdueGap
// (the worker was down at that hour), and a failed automatic attempt is
// retried after retryGap.
const (
	scheduledGap = 20 * time.Hour
	overdueGap   = 26 * time.Hour
	retryGap     = 6 * time.Hour
)

func newBackupSchedule(store *postgres.Store, settings backupSettings) backupSchedule {
	schedule := backupSchedule{
		enabled: settings.Configured && !strings.EqualFold(strings.TrimSpace(os.Getenv("BACKUP_SCHEDULE")), "off"),
		hour:    envInt("BACKUP_HOUR", 3, 0, 23),
		daily:   envInt("BACKUP_KEEP_DAILY", 7, 1, 365),
		weekly:  envInt("BACKUP_KEEP_WEEKLY", 4, 0, 520),
		store:   store,
		service: &backups.Service{Store: store, Directory: settings.Directory},
	}
	if schedule.enabled {
		slog.Info("automatic backups are on", "hour_utc", schedule.hour, "keep_daily", schedule.daily, "keep_weekly", schedule.weekly)
	}
	return schedule
}

// run queues the automatic backup when it is due and removes automatic
// backups outside the retention. It is called hourly.
func (schedule backupSchedule) run(ctx context.Context, now time.Time) {
	if !schedule.enabled {
		return
	}
	gap := overdueGap
	if now.UTC().Hour() == schedule.hour {
		gap = scheduledGap
	}
	record, err := schedule.store.QueueAutomaticBackup(ctx, now, gap, retryGap)
	switch {
	case err == nil:
		slog.Info("queued the automatic backup", "backup", record.ID)
	case errors.Is(err, postgres.ErrBackupNotDue), errors.Is(err, postgres.ErrBackupInProgress):
	default:
		logPeriodicError("queue_automatic_backup", err)
	}
	prune, err := schedule.store.AutomaticBackupsToPrune(ctx, schedule.daily, schedule.weekly)
	if err != nil {
		logPeriodicError("list_automatic_backups", err)
		return
	}
	if len(prune) == 0 {
		return
	}
	removed, err := schedule.service.PruneAutomatic(prune)
	logPeriodicError("prune_automatic_backups", err)
	if removed > 0 {
		slog.Info("removed automatic backups outside the retention", "files", removed)
	}
}

// envInt reads a whole number within [low, high], else the fallback.
func envInt(name string, fallback, low, high int) int {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(name)))
	if err != nil || value < low || value > high {
		return fallback
	}
	return value
}

// backupScheduleView is the schedule the backup page shows; it runs whenever
// the core backup lane is enabled and a backup encryption key is configured.
func backupScheduleView(settings backupSettings, coreEnabled bool) httpapi.BackupSchedule {
	return httpapi.BackupSchedule{
		Enabled:    coreEnabled && settings.Configured && !strings.EqualFold(strings.TrimSpace(os.Getenv("BACKUP_SCHEDULE")), "off"),
		HourUTC:    envInt("BACKUP_HOUR", 3, 0, 23),
		KeepDaily:  envInt("BACKUP_KEEP_DAILY", 7, 1, 365),
		KeepWeekly: envInt("BACKUP_KEEP_WEEKLY", 4, 0, 520),
	}
}
