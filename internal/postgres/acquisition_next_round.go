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

// ownerRoundReason is the transition reason of a round the owner opened.
const ownerRoundReason = "owner opened a new bounded acquisition round after new eligible discovery"

// OpenNextAcquisitionRound is the owner's "start next round": it opens one new
// bounded round for a waiting workflow whose discovery holds a newly observed
// eligible release.
func (store *Store) OpenNextAcquisitionRound(ctx context.Context, workflowID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	if err := store.openNextAcquisitionRound(ctx, transaction, workflowID, now, "owner", ownerRoundReason); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// openNextAcquisitionRound is OpenNextAcquisitionRound inside the caller's
// serializable transaction. actor and reason are recorded on the transition:
// the owner, or the worker when a new upload matched the title. Every guard is
// the same for both, and a refusal has written nothing.
func (store *Store) openNextAcquisitionRound(ctx context.Context, transaction pgx.Tx, workflowID uuid.UUID, now time.Time, actor, reason string) error {
	var workflowState workflows.State
	var workflowRevision int64
	if err := transaction.QueryRow(ctx, `SELECT state,revision FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&workflowState, &workflowRevision); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if workflowState != workflows.StateWaiting {
		return refuse("round_not_waiting", "workflow is not waiting for a new acquisition round", "Only waiting workflows with an exhausted round can open a new round.")
	}
	var retainedOutputs int
	if err := transaction.QueryRow(ctx, `SELECT count(DISTINCT job.id) FROM altmount_jobs job
		JOIN altmount_output_inventories inventory ON inventory.job_id=job.id
		WHERE job.workflow_id=$1 AND job.acquisition_outcome IS NOT NULL AND job.acquisition_outcome <> 'output_verified'`, workflowID.String()).Scan(&retainedOutputs); err != nil {
		return err
	}
	if retainedOutputs >= store.AcquisitionLimits().RetainedFailedOutputs {
		return refuse("retained_output_limit_reached", "retained failed-output limit reached; owner storage review is required before another round", "The owner must review retained failed outputs (or raise ACQUISITION_RETAINED_OUTPUT_LIMIT) before another round.")
	}
	var exhaustedRoundText, readyCandidateText string
	var generation, readySequence int64
	err := transaction.QueryRow(ctx, `SELECT discovery.exhausted_round_id::text,discovery.ready_candidate_id::text,discovery.rescan_generation,discovery.ready_first_seen_sequence
		FROM workflow_retry_discovery discovery WHERE discovery.workflow_id=$1 AND discovery.state='ready' FOR UPDATE`, workflowID.String()).Scan(&exhaustedRoundText, &readyCandidateText, &generation, &readySequence)
	if errors.Is(err, pgx.ErrNoRows) {
		return refuse("no_release_ready", "no newly observed eligible release is ready for owner approval", "Wait for paced discovery, queue one with discover, or try open_round_from_known.")
	}
	if err != nil {
		return err
	}
	var ordinal int
	var cutoff, policyVersion int64
	var policySnapshot json.RawMessage
	if err := transaction.QueryRow(ctx, `SELECT round_ordinal,novelty_cutoff_sequence,policy_version,policy_snapshot FROM acquisition_rounds WHERE id=$1 AND workflow_id=$2 AND state='exhausted' FOR UPDATE`, exhaustedRoundText, workflowID.String()).Scan(&ordinal, &cutoff, &policyVersion, &policySnapshot); err != nil {
		return ErrConcurrentModification
	}
	if readySequence <= cutoff {
		return ErrConcurrentModification
	}
	var policyCurrent bool
	if err := transaction.QueryRow(ctx, `SELECT `+roundPolicyCurrentSQL("round", "profile")+` FROM workflows workflow JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
		JOIN acquisition_rounds round ON round.id=$2 AND round.workflow_id=workflow.id WHERE workflow.id=$1`, workflowID.String(), exhaustedRoundText).Scan(&policyCurrent); err != nil {
		return err
	}
	if !policyCurrent {
		return refuse("policy_changed", "the quality policy changed after this round was exhausted; apply the current policy to the profile instead of reopening the old snapshot", "Call POST /api/v1/settings/quality-profiles/{id}/apply-policy for this workflow's profile.")
	}
	var candidateValid bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM release_candidates candidate
		JOIN candidate_decisions decision ON decision.workflow_id=candidate.workflow_id AND decision.candidate_id=candidate.id
		WHERE candidate.workflow_id=$1 AND candidate.id=$2 AND candidate.first_seen_sequence=$3 AND decision.policy_version=$4 AND decision.verdict='eligible'
		AND NOT EXISTS(SELECT 1 FROM workflow_attempted_releases attempted WHERE attempted.workflow_id=candidate.workflow_id AND attempted.candidate_id=candidate.id)
		AND NOT EXISTS(SELECT 1 FROM workflow_release_exclusions exclusion WHERE exclusion.workflow_id=candidate.workflow_id AND exclusion.indexer_instance_id=candidate.indexer_instance_id AND exclusion.native_key=candidate.native_key)`+" AND NOT "+knownSubtitleFailureSQL("candidate")+`
	)`, workflowID.String(), readyCandidateText, readySequence, policyVersion).Scan(&candidateValid); err != nil {
		return err
	}
	if !candidateValid {
		return refuse("ready_release_no_longer_eligible", "the discovered release is no longer eligible; wait for a new complete discovery scan", "Wait for the next complete discovery scan, or queue one with discover.")
	}
	var baseline string
	err = transaction.QueryRow(ctx, `SELECT COALESCE(string_agg(version.id::text,',' ORDER BY version.id),'') FROM workflows requested
		LEFT JOIN workflows published ON published.media_id=requested.media_id AND published.variant=requested.variant AND published.edition=requested.edition
		LEFT JOIN library_link_versions version ON version.workflow_id=published.id AND version.state='current'
		WHERE requested.id=$1`, workflowID.String()).Scan(&baseline)
	if err != nil {
		return err
	}
	roundID := uuid.NewV7()
	if _, err := transaction.Exec(ctx, `INSERT INTO acquisition_rounds(id,workflow_id,round_ordinal,state,attempt_limit_snapshot,novelty_cutoff_sequence,policy_version,policy_snapshot,upgrade_baseline_link_versions,opened_at)
		VALUES($1,$2,$3,'open',$9,$4,$5,$6,$7,$8)`, roundID.String(), workflowID.String(), ordinal+1, cutoff, policyVersion, policySnapshot, baseline, now.UTC(), store.AcquisitionLimits().AttemptsPerRound); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1 AND rescan_generation=$3`, workflowID.String(), now.UTC(), generation); err != nil {
		return err
	}
	newRevision := workflowRevision + 1
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='searching',revision=$2,updated_at=$3,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND revision=$4`, workflowID.String(), newRevision, now.UTC(), workflowRevision); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at)
		VALUES($1,$2,$3,'searching',$5,$6,$4)`, workflowID.String(), newRevision, workflowState, now.UTC(), reason, actor); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"workflow_id": workflowID.String(), "round_id": roundID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		VALUES($1,'workflow',$2,$3,'workflow.search_requested',$4,$5,$5)`, uuid.NewV7().String(), workflowID.String(), newRevision, payload, now.UTC()); err != nil {
		return err
	}
	return nil
}
