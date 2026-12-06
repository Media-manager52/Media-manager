package backupstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrBackupNotDue means the scheduler's backup is not due: a recent backup
// exists, or a recent automatic attempt failed.
var ErrBackupNotDue = errors.New("no automatic backup is due")

// QueueAutomaticBackup queues the scheduler's backup when no backup (the
// owner's or an automatic one) was queued or verified within interval, and no
// automatic attempt failed within retryAfter. Both are checked under the
// backup lock, so the API and the worker never queue two.
func (store *Backups) QueueAutomaticBackup(ctx context.Context, now time.Time, interval, retryAfter time.Duration) (BackupRecord, error) {
	return store.createBackup(ctx, now, func(ctx context.Context, transaction pgx.Tx) (bool, error) {
		var recent bool
		err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM backup_records WHERE (state<>'failed' AND created_at > $1) OR (state='failed' AND created_at > $2 AND `+automaticBackup+`))`, now.Add(-interval), now.Add(-retryAfter)).Scan(&recent)
		return !recent, err
	})
}

// AutomaticBackupsToPrune lists the verified automatic backups that fall
// outside the retention: the newest daily ones and, beyond those, the newest
// one of each of the following weekly ones (ISO weeks, UTC). The owner's own
// backups are never listed.
func (store *Backups) AutomaticBackupsToPrune(ctx context.Context, daily, weekly int) ([]BackupRecord, error) {
	rows, err := store.Pool.Query(ctx, `SELECT `+backupColumns+` FROM backup_records WHERE state='verified' AND COALESCE(filename,'')<>'' AND `+automaticBackup+` ORDER BY created_at DESC LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var verified []BackupRecord
	for rows.Next() {
		item, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		verified = append(verified, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return outsideRetention(verified, daily, weekly), nil
}

// outsideRetention keeps the first daily records (newest first) and then the
// newest record of each of the next weekly ISO weeks that have none kept yet.
func outsideRetention(newestFirst []BackupRecord, daily, weekly int) []BackupRecord {
	var prune []BackupRecord
	keptWeeks := map[[2]int]bool{}
	weeksAdded := 0
	for index, item := range newestFirst {
		year, week := item.CreatedAt.UTC().ISOWeek()
		key := [2]int{year, week}
		switch {
		case index < daily:
			keptWeeks[key] = true
		case !keptWeeks[key] && weeksAdded < weekly:
			keptWeeks[key] = true
			weeksAdded++
		default:
			prune = append(prune, item)
		}
	}
	return prune
}
