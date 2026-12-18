package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) RequestAltMountReconciliation(ctx context.Context, workflowID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var jobText, workflowState, jobState, errorCode string
	var queueID *int64
	var revision int64
	var workflowRevision int64
	err = transaction.QueryRow(ctx, `SELECT job.id::text,workflow.state,workflow.revision,job.state,COALESCE(job.error_code,''),job.external_queue_id,job.revision
		FROM workflows workflow JOIN altmount_jobs job ON job.id=workflow.grab_attempt_id
		WHERE workflow.id=$1 FOR UPDATE OF workflow,job`, workflowID.String()).Scan(&jobText, &workflowState, &workflowRevision, &jobState, &errorCode, &queueID, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if workflowState == string(workflows.StateNeedsAttention) && jobState == "needs_attention" && infrastructureAttentionCode(errorCode) {
		nextWorkflowState, nextJobState := workflows.StateQueued, "queued"
		if queueID == nil {
			nextWorkflowState, nextJobState = workflows.StateTransportUnknown, "transport_unknown"
		}
		command, updateErr := transaction.Exec(ctx, `UPDATE altmount_jobs SET state=$2,revision=revision+1,last_reconciled_at=$3 WHERE id=$1 AND revision=$4 AND acquisition_closed_at IS NULL`, jobText, nextJobState, now.UTC(), revision)
		if updateErr != nil {
			return updateErr
		}
		if command.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
		command, updateErr = transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=revision+1,updated_at=$3,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND revision=$4`, workflowID.String(), nextWorkflowState, now.UTC(), workflowRevision)
		if updateErr != nil {
			return updateErr
		}
		if command.RowsAffected() != 1 {
			return ErrConcurrentModification
		}
		if _, updateErr := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,'owner requested recovery of the same retained AltMount job','owner',$5)`, workflowID.String(), workflowRevision+1, workflowState, nextWorkflowState, now.UTC()); updateErr != nil {
			return updateErr
		}
		revision++
	} else if queueID == nil || workflowState != string(workflows.StateQueued) || terminalAltMountState(jobState) {
		return ErrConcurrentModification
	}
	jobID, parseErr := uuid.Parse(jobText)
	if parseErr != nil {
		return parseErr
	}
	payload, _ := json.Marshal(map[string]string{"job_id": jobID.String(), "workflow_id": workflowID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'altmount_job',$2,$3,'altmount.reconcile_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), jobID.String(), revision, string(payload), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func infrastructureAttentionCode(code string) bool {
	switch code {
	case "altmount_identity_unresolved", "altmount_identity_ambiguous", "altmount_output_unavailable", "altmount_job_attention", "season_expectation_missing", "output_inspection_failed", "infrastructure_attention":
		return true
	default:
		return false
	}
}

func terminalAltMountState(state string) bool {
	switch state {
	case "import_complete", "failed", "cancelled", "removed", "needs_attention":
		return true
	default:
		return false
	}
}

func (store *Store) ScheduleAltMountReconcile(ctx context.Context, job AltMountJobContext, next time.Time) error {
	payload, _ := json.Marshal(map[string]string{"job_id": job.JobID.String(), "workflow_id": job.Workflow.ID.String()})
	_, err := store.Pool.Exec(ctx, `WITH bumped AS (
		UPDATE altmount_jobs job SET last_reconciled_at=now(),revision=job.revision+1
		WHERE job.id=$1 AND job.revision=$5 AND EXISTS(SELECT 1 FROM workflows workflow WHERE workflow.id=job.workflow_id AND workflow.grab_attempt_id=job.id)
		RETURNING job.revision
	) INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) SELECT $2,'altmount_job',$1,revision,'altmount.reconcile_requested',$3,now(),$4 FROM bumped`, job.JobID.String(), uuid.NewV7().String(), string(payload), next.UTC(), int64(job.JobRevision))
	return err
}

func (store *Store) ObserveAltMountAndReschedule(ctx context.Context, job AltMountJobContext, item AltMountQueueObservation, phase AltMountPhase, next time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var currentAttempt *string
	var current workflows.State
	var workflowRevision int64
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, job.Workflow.ID.String()).Scan(&current, &workflowRevision, &currentAttempt); err != nil {
		return err
	}
	if currentAttempt == nil || *currentAttempt != job.JobID.String() {
		return transaction.Commit(ctx)
	}
	var persistedJobRevision int64
	if err := transaction.QueryRow(ctx, `SELECT revision FROM altmount_jobs WHERE id=$1 FOR UPDATE`, job.JobID.String()).Scan(&persistedJobRevision); err != nil {
		return err
	}
	if uint64(persistedJobRevision) != job.JobRevision {
		return transaction.Commit(ctx)
	}
	payload := item.Payload
	if len(payload) == 0 {
		payload, _ = json.Marshal(item)
	}
	digest := sha256Bytes(payload)
	observationKey := sha256Bytes([]byte(item.UpdatedAt.UTC().String() + "\x00" + item.Status + "\x00" + item.Stage))
	if _, err := transaction.Exec(ctx, `INSERT INTO altmount_job_observations(id,job_id,observation_key,external_state,payload_sha256,source_timestamp,observed_at) VALUES($1,$2,$3,$4,$5,$6,now()) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), job.JobID.String(), observationKey, item.Status, digest, item.UpdatedAt); err != nil {
		return err
	}
	jobState := string(phase)
	if phase == AltMountPhasePaused {
		jobState = "queued"
	}
	var nextJobRevision int64
	percent, stage := altMountProgress(item)
	if err := transaction.QueryRow(ctx, `UPDATE altmount_jobs SET state=$2,last_reconciled_at=now(),revision=revision+1,progress_percent=$4,progress_stage=$5,progress_observed_at=now() WHERE id=$1 AND revision=$3 RETURNING revision`, job.JobID.String(), jobState, persistedJobRevision, percent, stage).Scan(&nextJobRevision); err != nil {
		return err
	}
	workflowState := current
	if phase == AltMountPhaseQueued || phase == AltMountPhasePaused || phase == AltMountPhaseProcessing {
		if current != workflows.StateStreamingReady {
			workflowState = workflows.StateQueued
		}
	} else if phase == AltMountPhaseStreamingReady {
		workflowState = workflows.StateStreamingReady
	} else if phase == AltMountPhaseFailed || phase == AltMountPhaseNeedsAttention {
		workflowState = workflows.StateNeedsAttention
	}
	if workflowState != current {
		probe := workflows.Workflow{State: current, Revision: uint64(workflowRevision)}
		if _, err := probe.Transition(workflowState, "AltMount phase observed", "worker", time.Now().UTC()); err != nil {
			return ErrConcurrentModification
		}
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=revision+1,updated_at=now() WHERE id=$1 AND grab_attempt_id=$3`, job.Workflow.ID.String(), workflowState, job.JobID.String()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,'AltMount phase observed','worker',now())`, job.Workflow.ID.String(), workflowRevision+1, current, workflowState); err != nil {
			return err
		}
	}
	if !next.IsZero() {
		eventPayload, _ := json.Marshal(map[string]string{"job_id": job.JobID.String(), "workflow_id": job.Workflow.ID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'altmount_job',$2,$3,'altmount.reconcile_requested',$4,now(),$5)`, uuid.NewV7().String(), job.JobID.String(), nextJobRevision, string(eventPayload), next.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
