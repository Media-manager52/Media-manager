package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) MarkPlexRefreshRequested(ctx context.Context, scan PlexScanContext, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	// The confirmation window starts when Plex is actually asked to refresh,
	// not when the scan was planned, so time spent waiting in the outbox never
	// counts against Plex.
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='polling',revision=revision+1,deadline_at=GREATEST(deadline_at,$3) WHERE id=$1 AND state='planned' AND revision=$2`, scan.ID.String(), int64(scan.Revision), time.Now().UTC().Add(plexConfirmationWindow))
	if err != nil {
		return err
	}
	if command.RowsAffected() == 0 {
		var state string
		if err := transaction.QueryRow(ctx, `SELECT state FROM plex_scan_requests WHERE id=$1`, scan.ID.String()).Scan(&state); err != nil {
			return err
		}
		if state == "polling" || state == "confirmed" {
			return transaction.Commit(ctx)
		}
		return ErrConcurrentModification
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scan.ID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,$3,'plex.confirm_requested',$4,now(),$5)`, uuid.NewV7().String(), scan.ID.String(), int64(scan.Revision+1), string(payload), next.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) ReschedulePlexConfirmation(ctx context.Context, scan PlexScanContext, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var revision int64
	if err := transaction.QueryRow(ctx, `UPDATE plex_scan_requests SET revision=revision+1,poll_attempts=poll_attempts+1,last_polled_at=now() WHERE id=$1 AND state='polling' AND revision=$2 RETURNING revision`, scan.ID.String(), int64(scan.Revision)).Scan(&revision); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scan.ID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,$3,'plex.confirm_requested',$4,now(),$5)`, uuid.NewV7().String(), scan.ID.String(), revision, string(payload), next.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) TimeoutPlexScan(ctx context.Context, scan PlexScanContext, detail string, now time.Time) error {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "Plex did not confirm every expected path before the deadline"
	}
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var scanState string
	var scanRevision, workflowRevision int64
	var deadline time.Time
	var workflowState workflows.State
	if err := transaction.QueryRow(ctx, `SELECT request.state,request.revision,request.deadline_at,workflow.state,workflow.revision FROM plex_scan_requests request JOIN workflows workflow ON workflow.id=request.workflow_id WHERE request.id=$1 FOR UPDATE OF request,workflow`, scan.ID.String()).Scan(&scanState, &scanRevision, &deadline, &workflowState, &workflowRevision); err != nil {
		return err
	}
	if scanState == "timed_out" || scanState == "confirmed" {
		return transaction.Commit(ctx)
	}
	if scanState != "planned" && scanState != "polling" || workflowState != workflows.StatePlexScanning || uint64(scanRevision) != scan.Revision || now.Before(deadline) {
		return ErrConcurrentModification
	}
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='timed_out',revision=revision+1,completed_at=$2 WHERE id=$1 AND state IN ('planned','polling') AND revision=$3`, scan.ID.String(), now.UTC(), scanRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	command, err = transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',revision=revision+1,updated_at=$2,attention_code='plex_timeout',attention_detail=$4 WHERE id=$1 AND state='plex_scanning' AND revision=$3`, scan.Workflow.ID.String(), now.UTC(), workflowRevision, detail)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'plex_scanning','needs_attention','Plex confirmation timed out','worker',$3) ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), workflowRevision+1, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
