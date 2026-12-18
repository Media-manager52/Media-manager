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

func recordDuplicatePackage(ctx context.Context, transaction pgx.Tx, retrieval RetrievalContext, current workflows.State, revision int64, now time.Time) (SubmissionIntent, error) {
	const detail = "exact NZB package was already submitted in this workflow"
	var indexerText, nativeKey string
	if err := transaction.QueryRow(ctx, `SELECT indexer_instance_id::text,native_key FROM release_candidates WHERE workflow_id=$1 AND id=$2`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String()).Scan(&indexerText, &nativeKey); err != nil {
		return SubmissionIntent{}, err
	}
	command, err := transaction.Exec(ctx, `INSERT INTO workflow_release_exclusions(workflow_id,candidate_id,indexer_instance_id,native_key,verification_id,failure_kind,reason,created_at)
		VALUES($1,$2,$3,$4,NULL,'duplicate_package',$5,$6)
		ON CONFLICT(workflow_id,indexer_instance_id,native_key) DO NOTHING`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String(), indexerText, nativeKey, detail, now.UTC())
	if err != nil {
		return SubmissionIntent{}, err
	}
	if command.RowsAffected() != 1 {
		return SubmissionIntent{}, ErrConcurrentModification
	}
	var skipped int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM workflow_release_exclusions WHERE workflow_id=$1 AND failure_kind='duplicate_package'`, retrieval.Workflow.ID.String()).Scan(&skipped); err != nil {
		return SubmissionIntent{}, err
	}
	var nextCandidateText string
	if skipped <= maxDuplicatePackageSkips {
		err = transaction.QueryRow(ctx, `SELECT candidate.id::text
			FROM release_candidates candidate
			JOIN candidate_decisions decision ON decision.workflow_id=candidate.workflow_id AND decision.candidate_id=candidate.id
			JOIN workflows workflow ON workflow.id=candidate.workflow_id
			JOIN acquisition_rounds round ON round.workflow_id=workflow.id AND round.state='open' AND round.policy_version=decision.policy_version`+indexerReliabilityJoinSQL("candidate")+`
			WHERE candidate.workflow_id=$1 AND decision.verdict='eligible'
			  AND NOT EXISTS (SELECT 1 FROM workflow_attempted_releases attempted WHERE attempted.workflow_id=candidate.workflow_id AND attempted.candidate_id=candidate.id)
			AND NOT EXISTS (SELECT 1 FROM workflow_release_exclusions denied WHERE denied.retrieval_round_id=round.id AND denied.indexer_instance_id=candidate.indexer_instance_id AND denied.retrieval_error_code IN ('newznab_http_401','newznab_http_403','oldboys_http_401','oldboys_http_403'))
			  AND NOT EXISTS (
			    SELECT 1 FROM workflow_release_exclusions exclusion
			    WHERE exclusion.workflow_id=candidate.workflow_id
			      AND exclusion.indexer_instance_id=candidate.indexer_instance_id
			      AND exclusion.native_key=candidate.native_key
			  )`+" AND NOT "+knownSubtitleFailureSQL("candidate")+`
			ORDER BY (candidate.first_seen_sequence>round.novelty_cutoff_sequence) DESC,`+providerUnusableSQL("candidate")+` ASC,decision.score DESC,`+indexerReliabilityOrderSQL+`,candidate.indexer_instance_id,candidate.native_key
			LIMIT 1`, retrieval.Workflow.ID.String()).Scan(&nextCandidateText)
	}
	if err == nil && nextCandidateText != "" {
		nextCandidateID, parseErr := uuid.Parse(nextCandidateText)
		if parseErr != nil {
			return SubmissionIntent{}, parseErr
		}
		newRevision := revision + 1
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET selected_release_id=$2,grab_attempt_id=NULL,revision=$3,updated_at=$4,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND revision=$5`, retrieval.Workflow.ID.String(), nextCandidateID.String(), newRevision, now.UTC(), revision); err != nil {
			return SubmissionIntent{}, err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO candidate_selections(workflow_id,candidate_id,selected_at,actor,reason) VALUES($1,$2,$3,'policy','next eligible candidate after exact duplicate package') ON CONFLICT(workflow_id) DO UPDATE SET candidate_id=EXCLUDED.candidate_id,selected_at=EXCLUDED.selected_at,actor=EXCLUDED.actor,reason=EXCLUDED.reason`, retrieval.Workflow.ID.String(), nextCandidateID.String(), now.UTC()); err != nil {
			return SubmissionIntent{}, err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$3,$4,'worker',$5)`, retrieval.Workflow.ID.String(), newRevision, current, detail+"; next eligible candidate selected", now.UTC()); err != nil {
			return SubmissionIntent{}, err
		}
		payload, _ := json.Marshal(map[string]string{"workflow_id": retrieval.Workflow.ID.String(), "candidate_id": nextCandidateID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'release.retrieve_requested',$4,$5,$5)`, uuid.NewV7().String(), retrieval.Workflow.ID.String(), newRevision, string(payload), now.UTC()); err != nil {
			return SubmissionIntent{}, err
		}
		if err := transaction.Commit(ctx); err != nil {
			return SubmissionIntent{}, err
		}
		return SubmissionIntent{State: string(current), ShouldSubmit: false, DuplicatePackage: true, NextCandidateID: &nextCandidateID}, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SubmissionIntent{}, err
	}
	attentionCode := "duplicate_package_no_alternate"
	attentionDetail := "The next eligible release resolved to an exact package already submitted in this workflow, and no unexcluded eligible candidate remains."
	if skipped > maxDuplicatePackageSkips {
		attentionCode = "duplicate_package_skip_limit"
		attentionDetail = "The bounded exact-package duplicate skip limit was reached; owner review is required."
	}
	// No untried release is left: wait for a new one instead of the owner.
	if waiting, deadEndErr := roundDeadEndToWaiting(ctx, transaction, retrieval.Workflow.ID, attentionCode, detail, now); deadEndErr != nil {
		return SubmissionIntent{}, deadEndErr
	} else if waiting {
		if err := transaction.Commit(ctx); err != nil {
			return SubmissionIntent{}, err
		}
		return SubmissionIntent{State: string(workflows.StateWaiting), ShouldSubmit: false, DuplicatePackage: true}, nil
	}
	newRevision := revision + 1
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',selected_release_id=NULL,grab_attempt_id=NULL,revision=$2,updated_at=$3,attention_code=$4,attention_detail=$5 WHERE id=$1 AND revision=$6`, retrieval.Workflow.ID.String(), newRevision, now.UTC(), attentionCode, attentionDetail, revision); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE subtitle_verifications SET retry_state='no_alternate' WHERE workflow_id=$1 AND retry_state='queued'`, retrieval.Workflow.ID.String()); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'needs_attention',$4,'worker',$5)`, retrieval.Workflow.ID.String(), newRevision, current, attentionDetail, now.UTC()); err != nil {
		return SubmissionIntent{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return SubmissionIntent{}, err
	}
	return SubmissionIntent{State: "needs_attention", ShouldSubmit: false, DuplicatePackage: true}, nil
}
