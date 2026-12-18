package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) recordAttributableAcquisitionFailure(ctx context.Context, transaction pgx.Tx, job AltMountJobContext, verificationID *uuid.UUID, failureKind, failureCode, detail string, now time.Time) (acquisitionFailureResult, error) {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		detail = "completed AltMount output did not satisfy release requirements"
	}
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	var workflowState workflows.State
	var workflowRevision, jobRevision int64
	var currentJob *string
	var candidateText, indexerText, nativeKey, roundText string
	var roundSlot, attemptLimit int
	var packageIdentity []byte
	var terminal bool
	err := transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,workflow.grab_attempt_id::text,workflow.terminal_at IS NOT NULL,
		job.revision,job.candidate_id::text,candidate.indexer_instance_id::text,candidate.native_key,
		job.round_id::text,job.round_slot,round.attempt_limit_snapshot,job.nzb_package_sha256
		FROM workflows workflow
		JOIN altmount_jobs job ON job.workflow_id=workflow.id
		JOIN release_candidates candidate ON candidate.workflow_id=workflow.id AND candidate.id=job.candidate_id
		JOIN acquisition_rounds round ON round.workflow_id=workflow.id AND round.id=job.round_id
		WHERE workflow.id=$1 AND job.id=$2 FOR UPDATE OF workflow,job,round`, job.Workflow.ID.String(), job.JobID.String()).Scan(
		&workflowState, &workflowRevision, &currentJob, &terminal, &jobRevision, &candidateText, &indexerText, &nativeKey,
		&roundText, &roundSlot, &attemptLimit, &packageIdentity,
	)
	if err != nil {
		return acquisitionFailureResult{}, err
	}
	// A workflow the owner cancelled (or one already confirmed) keeps its last
	// grab attempt, so the attempt checks below alone would let a check that
	// was still running at cancellation reopen it for another search.
	if terminal || currentJob == nil || *currentJob != job.JobID.String() || uint64(jobRevision) != job.JobRevision || candidateText != job.CandidateID.String() {
		return acquisitionFailureResult{}, ErrConcurrentModification
	}
	var verification any
	if verificationID != nil {
		verification = verificationID.String()
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_release_exclusions(workflow_id,candidate_id,indexer_instance_id,native_key,verification_id,failure_kind,reason,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT(workflow_id,indexer_instance_id,native_key) DO NOTHING`, job.Workflow.ID.String(), candidateText, indexerText, nativeKey, verification, failureKind, detail, now.UTC()); err != nil {
		return acquisitionFailureResult{}, err
	}
	if len(packageIdentity) == sha256.Size {
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_package_exclusions(workflow_id,package_sha256,job_id,candidate_id,failure_kind,reason,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(workflow_id,package_sha256) DO NOTHING`, job.Workflow.ID.String(), packageIdentity, job.JobID.String(), candidateText, failureCode, detail, now.UTC()); err != nil {
			return acquisitionFailureResult{}, err
		}
	}
	command, err := transaction.Exec(ctx, `UPDATE altmount_jobs SET state='needs_attention',revision=revision+1,last_reconciled_at=$2,error_code=$3,error_detail=$4,acquisition_outcome=$3,acquisition_closed_at=$2 WHERE id=$1 AND revision=$5`, job.JobID.String(), now.UTC(), failureCode, detail, jobRevision)
	if err != nil {
		return acquisitionFailureResult{}, err
	}
	if command.RowsAffected() != 1 {
		return acquisitionFailureResult{}, ErrConcurrentModification
	}
	exhausted := roundSlot >= attemptLimit
	attentionCode, attentionDetail := "", ""
	if exhausted {
		attentionCode = workflows.AttentionRoundExhaustedWaitingNewIdentity
		attentionDetail = fmt.Sprintf("All %d acquisition slots in this round were used. Scheduled discovery will wait for a newly observed eligible release; when automatic rounds are on another round opens once one is found, otherwise the owner opens it.", attemptLimit)
		if err := exhaustOpenRound(ctx, transaction, job.Workflow.ID, roundText, failureCode, now); err != nil {
			return acquisitionFailureResult{}, err
		}
	}
	newRevision := workflowRevision + 2
	command, err = transaction.Exec(ctx, `UPDATE workflows SET state='waiting',selected_release_id=NULL,grab_attempt_id=NULL,revision=$2,updated_at=$3,attention_code=NULLIF($4,''),attention_detail=NULLIF($5,'') WHERE id=$1 AND revision=$6`, job.Workflow.ID.String(), newRevision, now.UTC(), attentionCode, attentionDetail, workflowRevision)
	if err != nil {
		return acquisitionFailureResult{}, err
	}
	if command.RowsAffected() != 1 {
		return acquisitionFailureResult{}, ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES
		($1,$2,$4,'needs_attention',$5,'worker',$6),
		($1,$3,'needs_attention','waiting',$7,'worker',$6)`, job.Workflow.ID.String(), workflowRevision+1, newRevision, workflowState, detail, now.UTC(), func() string {
		if exhausted {
			return attentionDetail
		}
		return fmt.Sprintf("%d acquisition slots remain; exact failed release and package excluded", attemptLimit-roundSlot)
	}()); err != nil {
		return acquisitionFailureResult{}, err
	}
	if !exhausted {
		payload, _ := json.Marshal(map[string]any{"workflow_id": job.Workflow.ID.String(), "reason": "release-attributable verification failure; exact release and package excluded", "reuse_recent_answer": true})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
			VALUES($1,'workflow',$2,$3,'workflow.search_requested',$4,$5,$5)`, uuid.NewV7().String(), job.Workflow.ID.String(), newRevision, payload, now.UTC()); err != nil {
			return acquisitionFailureResult{}, err
		}
	}
	return acquisitionFailureResult{RetryQueued: !exhausted, RoundExhausted: exhausted}, nil
}

// exhaustOpenRound closes an open round as exhausted and starts paced retry
// discovery: the workflow waits for a newly observed eligible release, and
// an automatic (feed or rescan) round opens once one is found.
func exhaustOpenRound(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, roundText, closeReason string, now time.Time) error {
	var cutoff int64
	if err := transaction.QueryRow(ctx, `SELECT COALESCE(max(first_seen_sequence),0) FROM release_candidates WHERE workflow_id=$1`, workflowID.String()).Scan(&cutoff); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds SET state='exhausted',novelty_cutoff_sequence=$2,exhausted_at=$3,closed_at=$3,close_reason=$4 WHERE id=$1 AND state='open'`, roundText, cutoff, now.UTC(), closeReason); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE subtitle_verifications SET retry_state='exhausted' WHERE workflow_id=$1 AND retry_state='queued'`, workflowID.String()); err != nil {
		return err
	}
	var discoveryGeneration int64
	if err := transaction.QueryRow(ctx, `SELECT COALESCE((SELECT rescan_generation FROM workflow_retry_discovery WHERE workflow_id=$1),0)+1`, workflowID.String()).Scan(&discoveryGeneration); err != nil {
		return err
	}
	next := retryDiscoveryAt(workflowID, discoveryGeneration, 0, now)
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_retry_discovery(workflow_id,exhausted_round_id,state,rescan_generation,next_rescan_at,complete_no_new_scans,pending_indexer_ids,created_at,updated_at)
		VALUES($1,$2,'waiting',$3,$4,0,NULL,$5,$5)
		ON CONFLICT(workflow_id) DO UPDATE SET exhausted_round_id=EXCLUDED.exhausted_round_id,state='waiting',rescan_generation=EXCLUDED.rescan_generation,next_rescan_at=EXCLUDED.next_rescan_at,last_scan_at=NULL,last_scan_complete=NULL,complete_no_new_scans=0,pending_indexer_ids=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=EXCLUDED.updated_at`, workflowID.String(), roundText, discoveryGeneration, next.UTC(), now.UTC()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"workflow_id": workflowID.String(), "rescan_generation": discoveryGeneration})
	_, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		VALUES($1,'workflow_retry_discovery',$2,$3,'workflow.discovery_rescan_requested',$4,$5,$6)`, uuid.NewV7().String(), workflowID.String(), discoveryGeneration, payload, now.UTC(), next.UTC())
	return err
}

func (store *Store) CompleteReleaseFailure(ctx context.Context, job AltMountJobContext, failureCode, detail string, now time.Time) error {
	failureKind := failureCode
	switch failureCode {
	case "season_pack_incomplete", "movie_primary_ambiguous", "output_empty", "media_identity_mismatch", "media_corrupt", "password_protected",
		"archive_unsupported", "no_playable_media", "release_incomplete", "resolution_mismatch", InspectionFailedCode:
	default:
		return errors.New("failure is not safely classified as release-attributable")
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	if _, err := store.recordAttributableAcquisitionFailure(ctx, transaction, job, nil, failureKind, failureCode, detail, now); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
