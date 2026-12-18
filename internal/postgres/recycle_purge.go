package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func (store *Store) PlanDueRecyclePurges(ctx context.Context, now time.Time, limit int) (int, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer transaction.Rollback(ctx)
	rows, err := transaction.Query(ctx, `SELECT id::text FROM recycle_entries WHERE state='retained' AND purge_after<=$1 AND confirmation_required=false ORDER BY purge_after,id FOR UPDATE SKIP LOCKED LIMIT $2`, now.UTC(), limit)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, value)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='purge_planned' WHERE id=$1`, id); err != nil {
			return 0, err
		}
		payload, _ := json.Marshal(map[string]string{"recycle_entry_id": id})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,3,'recycle.purge_requested',$3,$4,$4) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), id, string(payload), now.UTC()); err != nil {
			return 0, err
		}
	}
	return len(ids), transaction.Commit(ctx)
}

const RealFilePurgeConfirmation = "PURGE RETAINED ADOPTED FILE"

func (store *Store) RequestRealFilePurge(ctx context.Context, entryID uuid.UUID, confirmation string, now time.Time) error {
	if confirmation != RealFilePurgeConfirmation {
		return errors.New("exact retained real-file purge confirmation is required")
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state, entryKind, purpose string
	var purgeAfter time.Time
	var confirmationRequired bool
	if err := transaction.QueryRow(ctx, `SELECT state,entry_kind,purpose,purge_after,confirmation_required FROM recycle_entries WHERE id=$1 FOR UPDATE`, entryID.String()).Scan(&state, &entryKind, &purpose, &purgeAfter, &confirmationRequired); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if state != "retained" || entryKind != "real_file" || purpose != "upgrade_displacement" || !confirmationRequired {
		return errors.New("recycle entry is not an owner-confirmed real-file purge candidate")
	}
	if now.UTC().Before(purgeAfter) {
		return errors.New("the 30-day retained-file period has not elapsed")
	}
	if _, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='purge_planned',confirmed_by='owner',confirmed_at=$2 WHERE id=$1`, entryID.String(), now.UTC()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"recycle_entry_id": entryID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'recycle_entry',$2,3,'recycle.purge_requested',$3,$4,$4) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), entryID.String(), payload, now.UTC()); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"retention_elapsed": true, "real_file": true, "confirmation": "exact"})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','recycle.real_file_purge_confirmed','recycle_entry',$2,$3,$4)`, uuid.NewV7().String(), entryID.String(), detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) MarkRecyclePurged(ctx context.Context, entryID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var mediaText, cycleText, entryKind, purpose string
	var adoptedText *string
	if err := transaction.QueryRow(ctx, `SELECT media_id::text,cycle_id::text,entry_kind,purpose,adopted_file_id::text FROM recycle_entries WHERE id=$1`, entryID.String()).Scan(&mediaText, &cycleText, &entryKind, &purpose, &adoptedText); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `SELECT 1 FROM media_items WHERE id=$1 FOR UPDATE`, mediaText); err != nil {
		return err
	}
	command, err := transaction.Exec(ctx, `UPDATE recycle_entries SET state='purged',confirmed_at=COALESCE(confirmed_at,$2),confirmed_by=COALESCE(confirmed_by,'automatic-link-retention') WHERE id=$1 AND state='purge_planned'`, entryID.String(), now.UTC())
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var state string
		if err := transaction.QueryRow(ctx, `SELECT state FROM recycle_entries WHERE id=$1`, entryID.String()).Scan(&state); err != nil {
			return err
		}
		if state != "purged" {
			return ErrConcurrentModification
		}
	}
	if entryKind == "real_file" {
		if purpose != "upgrade_displacement" || adoptedText == nil {
			return errors.New("invalid real-file purge provenance")
		}
		adoptedCommand, err := transaction.Exec(ctx, `UPDATE adopted_files SET state='purged',purged_at=COALESCE(purged_at,$2) WHERE id=$1 AND state IN ('retained','purged')`, *adoptedText, now.UTC())
		if err != nil {
			return err
		}
		if adoptedCommand.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
	}
	var remaining, restored int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state NOT IN ('purged','restored')),count(*) FILTER (WHERE state='restored') FROM recycle_entries WHERE media_id=$1 AND cycle_id=$2`, mediaText, cycleText).Scan(&remaining, &restored); err != nil {
		return err
	}
	var deletedAt *time.Time
	if err := transaction.QueryRow(ctx, `SELECT deleted_at FROM media_items WHERE id=$1`, mediaText).Scan(&deletedAt); err != nil {
		return err
	}
	if purpose == "media_delete" && remaining == 0 && deletedAt != nil && restored > 0 {
		if _, err := transaction.Exec(ctx, `UPDATE media_items SET deleted_at=NULL,revision=revision+1,updated_at=$2 WHERE id=$1`, mediaText, now.UTC()); err != nil {
			return err
		}
	}
	if purpose == "media_delete" && remaining == 0 && deletedAt != nil && restored == 0 {
		if _, err := transaction.Exec(ctx, `UPDATE external_identities SET state='unverified',source=source || ':recycle_purged' WHERE media_id=$1 AND state='verified'`, mediaText); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'system','media.identity_released_after_recycle','media',$2,'{"source_files_retained":true}',$3)`, uuid.NewV7().String(), mediaText, now.UTC()); err != nil {
			return err
		}
	}
	if entryKind == "real_file" && command.RowsAffected() == 1 {
		detail, _ := json.Marshal(map[string]any{"retention_elapsed": true, "owner_confirmed": true, "fingerprint_matched": true})
		if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'worker','recycle.real_file_purged','recycle_entry',$2,$3,$4)`, uuid.NewV7().String(), entryID.String(), detail, now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
