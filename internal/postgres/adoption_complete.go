package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

func (store *Store) CompleteAdoptionExecution(ctx context.Context, batchID uuid.UUID, confirmations []AdoptionPlexConfirmation, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state string
	if err := transaction.QueryRow(ctx, `SELECT state FROM adoption_batches WHERE id=$1 FOR UPDATE`, batchID.String()).Scan(&state); err != nil {
		return err
	}
	if state == "complete" {
		return transaction.Commit(ctx)
	}
	if state != "executing" {
		return ErrConcurrentModification
	}
	for _, confirmation := range confirmations {
		if confirmation.ItemID == (uuid.UUID{}) || !strings.HasPrefix(confirmation.ObservedPath, "/") || strings.TrimSpace(confirmation.RatingKey) == "" || strings.TrimSpace(confirmation.ProviderGUID) == "" {
			return errors.New("invalid adoption Plex confirmation")
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO adoption_plex_confirmations(id,batch_id,item_id,observed_path,rating_key,provider_guid,confirmed_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(item_id,observed_path) DO NOTHING`, uuid.NewV7().String(), batchID.String(), confirmation.ItemID.String(), confirmation.ObservedPath, confirmation.RatingKey, confirmation.ProviderGUID, confirmation.ConfirmedAt.UTC()); err != nil {
			return err
		}
	}
	var approved, confirmed int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FILTER (WHERE item.review_state='approved'),count(DISTINCT confirmation.item_id) FROM adoption_items item LEFT JOIN adoption_plex_confirmations confirmation ON confirmation.item_id=item.id WHERE item.batch_id=$1`, batchID.String()).Scan(&approved, &confirmed); err != nil {
		return err
	}
	if approved != confirmed {
		return errors.New("not every adopted item has Plex confirmation")
	}
	_, err = transaction.Exec(ctx, `INSERT INTO adopted_files(
		id,adoption_batch_id,adoption_item_id,media_id,root_id,quality_profile_id,variant,
		original_source_root,original_relative,destination_relative,source_size,source_modtime_ns,
		plex_observed_path,plex_item_key,provider_guid,quality_evidence_state,quality_evidence,state,verified_at)
		SELECT item.id,item.batch_id,item.id,item.media_id,item.root_id,item.quality_profile_id,item.variant,
			batch.source_root,item.original_relative,item.proposed_relative,operation.source_size,operation.source_modtime_ns,
			confirmation.observed_path,confirmation.rating_key,confirmation.provider_guid,'media_info',operation.media_info,'current',confirmation.confirmed_at
		FROM adoption_items item
		JOIN adoption_batches batch ON batch.id=item.batch_id
		JOIN LATERAL (
			SELECT source_size,source_modtime_ns,media_info FROM adoption_operations
			WHERE item_id=item.id AND kind='primary' AND state='verified' AND media_info IS NOT NULL
			ORDER BY ordinal LIMIT 1
		) operation ON true
		JOIN LATERAL (
			SELECT observed_path,rating_key,provider_guid,confirmed_at FROM adoption_plex_confirmations
			WHERE item_id=item.id ORDER BY confirmed_at DESC,id DESC LIMIT 1
		) confirmation ON true
		WHERE item.batch_id=$1 AND item.review_state='approved'
		ON CONFLICT(adoption_item_id) DO NOTHING`, batchID.String())
	if err != nil {
		return err
	}
	var represented int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM adopted_files WHERE adoption_batch_id=$1`, batchID.String()).Scan(&represented); err != nil {
		return err
	}
	if represented != approved {
		return errors.New("not every adopted item has durable current-file provenance")
	}
	monitoringChanges, searches, err := store.applyAdoptionMonitoring(ctx, transaction, batchID, now)
	if err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_items SET execution_state='complete' WHERE batch_id=$1 AND review_state='approved'`, batchID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_batches SET state='complete',completed_at=$2 WHERE id=$1`, batchID.String(), now.UTC()); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"items": approved, "plex_confirmed": confirmed, "current_files_recorded": represented, "quality_evidence": "media_info", "monitoring_changes": monitoringChanges, "searches_queued": searches, "rollback_required": false})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'system','adoption.execution_completed','adoption_batch',$2,$3,$4)`, uuid.NewV7().String(), batchID.String(), detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) RecordAdoptionPlexConfirmation(ctx context.Context, batchID uuid.UUID, confirmation AdoptionPlexConfirmation) error {
	if confirmation.ItemID == (uuid.UUID{}) || !strings.HasPrefix(confirmation.ObservedPath, "/") || strings.TrimSpace(confirmation.RatingKey) == "" || strings.TrimSpace(confirmation.ProviderGUID) == "" {
		return errors.New("invalid adoption Plex confirmation")
	}
	command, err := store.Pool.Exec(ctx, `INSERT INTO adoption_plex_confirmations(id,batch_id,item_id,observed_path,rating_key,provider_guid,confirmed_at) SELECT $1,$2,$3,$4,$5,$6,$7 WHERE EXISTS(SELECT 1 FROM adoption_items WHERE id=$3 AND batch_id=$2 AND review_state='approved') ON CONFLICT(item_id,observed_path) DO NOTHING`, uuid.NewV7().String(), batchID.String(), confirmation.ItemID.String(), confirmation.ObservedPath, confirmation.RatingKey, confirmation.ProviderGUID, confirmation.ConfirmedAt.UTC())
	if err == nil && command.RowsAffected() == 0 {
		var exists bool
		if queryErr := store.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM adoption_plex_confirmations WHERE item_id=$1 AND observed_path=$2)`, confirmation.ItemID.String(), confirmation.ObservedPath).Scan(&exists); queryErr != nil {
			return queryErr
		}
		if !exists {
			return ErrNotFound
		}
	}
	return err
}

func (store *Store) FailAdoptionExecution(ctx context.Context, batchID uuid.UUID, detail string, now time.Time) error {
	detail = strings.TrimSpace(detail)
	detail = dbcore.TruncateText(detail, 200)
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	if _, err := transaction.Exec(ctx, `UPDATE adoption_batches SET state='failed',completed_at=$2 WHERE id=$1 AND state='executing'`, batchID.String(), now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE adoption_items SET execution_state='failed' WHERE batch_id=$1 AND review_state='approved'`, batchID.String()); err != nil {
		return err
	}
	auditDetail, _ := json.Marshal(map[string]any{"reason": detail, "rollback_attempted": true})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'system','adoption.execution_failed','adoption_batch',$2,$3,$4)`, uuid.NewV7().String(), batchID.String(), auditDetail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
