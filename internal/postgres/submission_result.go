package postgres

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) MarkAltMountSubmitted(ctx context.Context, workflowID, jobID uuid.UUID, queueID int64, now time.Time) error {
	return store.finishSubmission(ctx, workflowID, jobID, &queueID, "queued", workflows.StateQueued, "AltMount accepted the NZB", now)
}
func (store *Store) MarkAltMountUnknown(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) error {
	return store.finishSubmission(ctx, workflowID, jobID, nil, "transport_unknown", workflows.StateTransportUnknown, "AltMount upload result is ambiguous", now)
}
func (store *Store) MarkAltMountFailed(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) error {
	return store.finishSubmission(ctx, workflowID, jobID, nil, "failed", workflows.StateNeedsAttention, "AltMount definitively rejected the NZB", now)
}

func (store *Store) finishSubmission(ctx context.Context, workflowID, jobID uuid.UUID, queueID *int64, jobState string, workflowState workflows.State, reason string, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var current workflows.State
	var revision int64
	if err := transaction.QueryRow(ctx, `SELECT state,revision FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&current, &revision); err != nil {
		return err
	}
	if current != workflows.StateSubmitting {
		return ErrConcurrentModification
	}
	var jobRevision int64
	if err := transaction.QueryRow(ctx, `UPDATE altmount_jobs SET state=$2,external_queue_id=$3::bigint,submitted_at=CASE WHEN $3::bigint IS NULL THEN submitted_at ELSE $4 END,last_reconciled_at=$4,revision=revision+1,
		error_code=CASE WHEN $2='failed' THEN 'altmount_submission_rejected' ELSE error_code END,
		error_detail=CASE WHEN $2='failed' THEN $5 ELSE error_detail END,
		acquisition_outcome=CASE WHEN $2='failed' THEN 'execution_failed' ELSE acquisition_outcome END,
		acquisition_closed_at=CASE WHEN $2='failed' THEN $4 ELSE acquisition_closed_at END
		WHERE id=$1 RETURNING revision`, jobID.String(), jobState, queueID, now.UTC(), reason).Scan(&jobRevision); err != nil {
		return err
	}
	attentionCode := ""
	if jobState == "failed" {
		attentionCode = "altmount_submission_rejected"
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=revision+1,updated_at=$3,attention_code=NULLIF($5,''),attention_detail=CASE WHEN $5='' THEN attention_detail ELSE $6 END WHERE id=$1 AND revision=$4`, workflowID.String(), workflowState, now.UTC(), revision, attentionCode, reason); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,$5,'worker',$6)`, workflowID.String(), revision+1, current, workflowState, reason, now.UTC()); err != nil {
		return err
	}
	if workflowState == workflows.StateQueued || workflowState == workflows.StateTransportUnknown {
		payload, _ := json.Marshal(map[string]string{"workflow_id": workflowID.String(), "job_id": jobID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'altmount_job',$2,$3,'altmount.reconcile_requested',$4,$5,$5)`, uuid.NewV7().String(), jobID.String(), jobRevision, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
