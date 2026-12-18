package importliststore

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

// queueSync adds one sync event for a list unless one is already waiting.
func queueSync(ctx context.Context, transaction pgx.Tx, id string, now time.Time) (bool, error) {
	var waiting bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM outbox_events WHERE aggregate_type='import_list' AND aggregate_id=$1 AND event_type='import_list.sync_requested' AND completed_at IS NULL)`, id).Scan(&waiting); err != nil {
		return false, err
	}
	if waiting {
		return false, nil
	}
	var revision int64
	if err := transaction.QueryRow(ctx, `UPDATE import_lists SET sync_revision=sync_revision+1 WHERE id=$1 RETURNING sync_revision`, id).Scan(&revision); err != nil {
		return false, err
	}
	payload, _ := json.Marshal(map[string]string{"import_list_id": id})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'import_list',$2,$3,'import_list.sync_requested',$4,$5,$5)`, uuid.NewV7().String(), id, revision, string(payload), now.UTC()); err != nil {
		return false, err
	}
	return true, nil
}

// QueueDueImportListSyncs queues a read of every followed list that is due.
func (store *ImportLists) QueueDueImportListSyncs(ctx context.Context, now time.Time) (int, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer transaction.Rollback(ctx)
	rows, err := transaction.Query(ctx, `SELECT id::text FROM import_lists WHERE provider='mdblist' AND enabled AND (next_sync_at IS NULL OR next_sync_at<=$1) ORDER BY next_sync_at NULLS FIRST,id LIMIT 50 FOR UPDATE SKIP LOCKED`, now.UTC())
	if err != nil {
		return 0, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	queued := 0
	for _, id := range ids {
		added, err := queueSync(ctx, transaction, id, now)
		if err != nil {
			return 0, err
		}
		if added {
			queued++
		}
		// The handler sets the real next read; this only keeps the ticker
		// from queueing the same list again while it waits.
		if _, err := transaction.Exec(ctx, `UPDATE import_lists SET next_sync_at=$2 WHERE id=$1`, id, now.UTC().Add(MDBListSyncInterval)); err != nil {
			return 0, err
		}
	}
	return queued, transaction.Commit(ctx)
}

// QueueImportListSync queues a read of one followed list now. It reports
// false when a read is already waiting.
func (store *ImportLists) QueueImportListSync(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	var provider string
	var enabled bool
	if err := transaction.QueryRow(ctx, `SELECT provider,enabled FROM import_lists WHERE id=$1 FOR UPDATE`, id.String()).Scan(&provider, &enabled); errors.Is(err, pgx.ErrNoRows) {
		return false, dbcore.ErrNotFound
	} else if err != nil {
		return false, err
	}
	if provider != "mdblist" || !enabled {
		return false, dbcore.Refuse("import_list_not_followed", "only a followed MDBList list that is turned on can be read now", "Turn the list on first.")
	}
	added, err := queueSync(ctx, transaction, id.String(), now)
	if err != nil {
		return false, err
	}
	return added, transaction.Commit(ctx)
}
