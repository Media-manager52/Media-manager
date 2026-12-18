package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) CompleteImport(ctx context.Context, job AltMountJobContext, publishable bool, detail string, now time.Time) error {
	return store.CompleteImportWithCode(ctx, job, publishable, "", detail, now)
}

func (store *Store) CompleteImportWithCode(ctx context.Context, job AltMountJobContext, publishable bool, attentionCode, detail string, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	workflowState := workflows.StateNeedsAttention
	jobState := "needs_attention"
	if publishable {
		workflowState = workflows.StateImportComplete
		jobState = "import_complete"
	}
	var revision int64
	var old workflows.State
	var currentAttempt *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, job.Workflow.ID.String()).Scan(&old, &revision, &currentAttempt); err != nil {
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
	if publishable && (old == workflows.StateImportComplete || old == workflows.StateVerifying || old == workflows.StatePublishing || old == workflows.StatePlexScanning || old == workflows.StatePlexConfirmed) {
		return transaction.Commit(ctx)
	}
	if !publishable && old == workflows.StateNeedsAttention {
		return transaction.Commit(ctx)
	}
	probe := workflows.Workflow{State: old, Revision: uint64(revision)}
	if _, err := probe.Transition(workflowState, detail, "worker", now); err != nil {
		return ErrConcurrentModification
	}
	outcome := attentionCode
	var closedAt any
	if publishable {
		outcome = "output_verified"
		closedAt = now.UTC()
	} else if outcome == "" {
		outcome = "infrastructure_attention"
	}
	if _, err := transaction.Exec(ctx, `UPDATE altmount_jobs SET state=$2,last_reconciled_at=$3,revision=revision+1,error_code=NULLIF($4,''),error_detail=NULLIF($5,''),acquisition_outcome=$7,acquisition_closed_at=$8 WHERE id=$1 AND revision=$6`, job.JobID.String(), jobState, now.UTC(), attentionCode, detail, persistedJobRevision, outcome, closedAt); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=revision+1,updated_at=$3,attention_code=NULLIF($4,''),attention_detail=NULLIF($5,'') WHERE id=$1 AND revision=$6 AND grab_attempt_id=$7`, job.Workflow.ID.String(), workflowState, now.UTC(), attentionCode, detail, revision, job.JobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,$5,'worker',$6)`, job.Workflow.ID.String(), revision+1, old, workflowState, detail, now.UTC()); err != nil {
		return err
	}
	if publishable {
		payload, _ := json.Marshal(map[string]string{"workflow_id": job.Workflow.ID.String(), "job_id": job.JobID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'library.publish_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), job.Workflow.ID.String(), revision+1, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}

// altMountProgress returns the progress AltMount itself reported, bounded to
// what the schema accepts. A missing or out-of-range percentage is stored as
// NULL rather than guessed, and the stage is only a short display label.
func altMountProgress(item AltMountQueueObservation) (*int16, *string) {
	var percent *int16
	if item.Percentage != nil && *item.Percentage >= 0 && *item.Percentage <= 100 {
		value := int16(*item.Percentage)
		percent = &value
	}
	var stage *string
	// The stage is display-only text from AltMount: keep it valid UTF-8 and
	// cut it by characters (the column allows 64), never mid-character, so a
	// long or non-ASCII label can never make PostgreSQL reject the job update.
	if trimmed := strings.TrimSpace(strings.ToValidUTF8(item.Stage, "")); trimmed != "" {
		if runes := []rune(trimmed); len(runes) > 64 {
			trimmed = strings.TrimSpace(string(runes[:64]))
		}
		stage = &trimmed
	}
	return percent, stage
}

// InfrastructureAttentionCode reports attention codes that are recovered by
// reconciling the same AltMount job rather than searching for another release.
func InfrastructureAttentionCode(code string) bool { return infrastructureAttentionCode(code) }
