package postgres

import (
	"context"
	"time"
	"uuid"
)

// QueueAltMountRepairSweeps schedules one repair sweep per enabled AltMount
// client for the current half-hour. Repeated calls in the same half-hour are
// no-ops, and no sweep is added while an earlier one has not finished (for
// example while Plex does not answer), so failing sweeps never pile up.
func (store *Store) QueueAltMountRepairSweeps(ctx context.Context, now time.Time) (int64, error) {
	bucket := now.UTC().Unix() / 1800
	command, err := store.Pool.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		SELECT gen_random_uuid(),'integration',integration.id,$1,'altmount.repair_sweep_requested',json_build_object('integration_id',integration.id::text),$2,$2
		FROM integration_instances integration WHERE integration.kind='altmount' AND integration.enabled
		  AND NOT EXISTS(SELECT 1 FROM outbox_events open WHERE open.event_type='altmount.repair_sweep_requested' AND open.aggregate_id=integration.id AND open.completed_at IS NULL)
		ON CONFLICT DO NOTHING`, bucket, now.UTC())
	if err != nil {
		return 0, err
	}
	return command.RowsAffected(), nil
}

// RepairBrokenReleaseTitles lists the release titles whose files are broken
// for the open repairs a workflow acquires a replacement for. Search rejects
// these exact titles.
func (store *Store) RepairBrokenReleaseTitles(ctx context.Context, workflowID uuid.UUID) ([]string, error) {
	rows, err := store.Pool.Query(ctx, `SELECT DISTINCT broken_release_title FROM altmount_repairs WHERE repair_workflow_id=$1 AND state='open' AND broken_release_title<>''`, workflowID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	titles := []string{}
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			return nil, err
		}
		titles = append(titles, title)
	}
	return titles, rows.Err()
}

// ListAltMountRepairs returns the most recent repairs, newest first.
func (store *Store) ListAltMountRepairs(ctx context.Context, limit int) ([]AltMountRepair, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := store.Pool.Query(ctx, `SELECT repair.id::text,repair.altmount_file_path,repair.media_id::text,COALESCE(media.title,''),repair.variant,repair.repair_workflow_id::text,
			repair.broken_release_title,repair.reason,repair.state,repair.detail,repair.created_at,repair.resolved_at,repair.retry_after
		FROM altmount_repairs repair LEFT JOIN media_items media ON media.id=repair.media_id
		ORDER BY repair.created_at DESC,repair.id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AltMountRepair{}
	for rows.Next() {
		var item AltMountRepair
		var idText string
		var mediaText, workflowText *string
		if err := rows.Scan(&idText, &item.AltMountFilePath, &mediaText, &item.Title, &item.Variant, &workflowText, &item.BrokenReleaseTitle, &item.Reason, &item.State, &item.Detail, &item.CreatedAt, &item.ResolvedAt, &item.RetryAfter); err != nil {
			return nil, err
		}
		item.ID, _ = uuid.Parse(idText)
		if mediaText != nil {
			parsed, _ := uuid.Parse(*mediaText)
			item.MediaID = &parsed
		}
		if workflowText != nil {
			parsed, _ := uuid.Parse(*workflowText)
			item.RepairWorkflowID = &parsed
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
