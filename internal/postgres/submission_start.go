package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) BeginAltMountSubmission(ctx context.Context, retrieval RetrievalContext, packageIdentity [sha256.Size]byte, now time.Time) (SubmissionIntent, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return SubmissionIntent{}, err
	}
	defer transaction.Rollback(ctx)
	// Always lock workflows before altmount_jobs to match search and
	// publication lock ordering and avoid 40P01 deadlocks.
	var current workflows.State
	var revision int64
	var selectedCandidate *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,selected_release_id::text FROM workflows WHERE id=$1 FOR UPDATE`, retrieval.Workflow.ID.String()).Scan(&current, &revision, &selectedCandidate); err != nil {
		return SubmissionIntent{}, err
	}
	var existingID, existingCandidate, filename, state string
	var queueID *int64
	var generation int
	err = transaction.QueryRow(ctx, `SELECT id::text,candidate_id::text,attempt_generation,upload_name,state,external_queue_id FROM altmount_jobs WHERE workflow_id=$1 ORDER BY attempt_generation DESC LIMIT 1 FOR UPDATE`, retrieval.Workflow.ID.String()).Scan(&existingID, &existingCandidate, &generation, &filename, &state, &queueID)
	if err == nil {
		parsed, _ := uuid.Parse(existingID)
		if existingCandidate == retrieval.CandidateID.String() && state == "import_complete" {
			if current != workflows.StateCandidateSelected {
				return SubmissionIntent{}, ErrConcurrentModification
			}
			if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='import_complete',grab_attempt_id=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, retrieval.Workflow.ID.String(), parsed.String(), now.UTC()); err != nil {
				return SubmissionIntent{}, err
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'import_complete','resumed verified AltMount import','worker',$4)`, retrieval.Workflow.ID.String(), revision+1, current, now.UTC()); err != nil {
				return SubmissionIntent{}, err
			}
			payload, _ := json.Marshal(map[string]string{"workflow_id": retrieval.Workflow.ID.String(), "job_id": parsed.String()})
			if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'library.publish_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), retrieval.Workflow.ID.String(), revision+1, string(payload), now.UTC()); err != nil {
				return SubmissionIntent{}, err
			}
			if commitErr := transaction.Commit(ctx); commitErr != nil {
				return SubmissionIntent{}, commitErr
			}
			return SubmissionIntent{JobID: parsed, Filename: filename, State: state, ExternalQueueID: queueID, ShouldSubmit: false}, nil
		}
		terminal := state == "failed" || state == "cancelled" || state == "removed" || state == "needs_attention" || state == "import_complete"
		if !terminal {
			if commitErr := transaction.Commit(ctx); commitErr != nil {
				return SubmissionIntent{}, commitErr
			}
			return SubmissionIntent{JobID: parsed, Filename: filename, State: state, ExternalQueueID: queueID, ShouldSubmit: false}, nil
		}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SubmissionIntent{}, err
	}
	if current != workflows.StateCandidateSelected || uint64(revision) != retrieval.Workflow.Revision || selectedCandidate == nil || *selectedCandidate != retrieval.CandidateID.String() {
		return SubmissionIntent{}, ErrConcurrentModification
	}
	round, err := store.ensureOpenAcquisitionRound(ctx, transaction, retrieval.Workflow.ID, now)
	if err != nil {
		return SubmissionIntent{}, err
	}
	var currentBaseline string
	err = transaction.QueryRow(ctx, `SELECT COALESCE(string_agg(version.id::text,',' ORDER BY version.id),'') FROM workflows requested
		LEFT JOIN workflows published ON published.media_id=requested.media_id AND published.variant=requested.variant AND published.edition=requested.edition
		LEFT JOIN library_link_versions version ON version.workflow_id=published.id AND version.state='current'
		WHERE requested.id=$1`, retrieval.Workflow.ID.String()).Scan(&currentBaseline)
	if err != nil {
		return SubmissionIntent{}, err
	}
	if round.UpgradeBaseline != currentBaseline {
		return SubmissionIntent{}, errors.New("current publication changed after the acquisition round opened; candidate must be re-evaluated")
	}
	var attemptedCandidate bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workflow_attempted_releases WHERE workflow_id=$1 AND candidate_id=$2)`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String()).Scan(&attemptedCandidate); err != nil {
		return SubmissionIntent{}, err
	}
	if attemptedCandidate {
		return SubmissionIntent{}, errors.New("exact release identity was already submitted in this workflow")
	}
	var roundSlot int
	if err := transaction.QueryRow(ctx, `SELECT count(*)+1 FROM altmount_jobs WHERE round_id=$1`, round.ID.String()).Scan(&roundSlot); err != nil {
		return SubmissionIntent{}, err
	}
	if roundSlot > round.AttemptLimit {
		return SubmissionIntent{}, errors.New("acquisition round attempt limit reached")
	}
	var retainedOutputs int
	if err := transaction.QueryRow(ctx, `SELECT count(DISTINCT job.id) FROM altmount_jobs job
		JOIN altmount_output_inventories inventory ON inventory.job_id=job.id
		WHERE job.workflow_id=$1 AND job.acquisition_outcome IS NOT NULL AND job.acquisition_outcome <> 'output_verified'`, retrieval.Workflow.ID.String()).Scan(&retainedOutputs); err != nil {
		return SubmissionIntent{}, err
	}
	if retainedOutputs >= store.AcquisitionLimits().RetainedFailedOutputs {
		return SubmissionIntent{}, errors.New("retained failed-output limit reached; owner storage review is required before another submission")
	}
	var priorJobText string
	err = transaction.QueryRow(ctx, `SELECT first_job_id::text FROM workflow_submitted_packages WHERE workflow_id=$1 AND package_sha256=$2`, retrieval.Workflow.ID.String(), packageIdentity[:]).Scan(&priorJobText)
	if err == nil {
		if _, parseErr := uuid.Parse(priorJobText); parseErr != nil {
			return SubmissionIntent{}, parseErr
		}
		return recordDuplicatePackage(ctx, transaction, retrieval, current, revision, now)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return SubmissionIntent{}, err
	}
	jobID := uuid.NewV7()
	filename = releaseSlug(retrieval.ReleaseTitle) + "--mm-" + jobID.String() + ".nzb"
	generation++
	if _, err := transaction.Exec(ctx, `INSERT INTO altmount_jobs(id,workflow_id,candidate_id,altmount_instance_id,attempt_generation,upload_name,state,submission_started_at,revision,nzb_package_sha256,round_id,round_slot) VALUES($1,$2,$3,$4,$5,$6,'submitting',$7,1,$8,$9,$10)`, jobID.String(), retrieval.Workflow.ID.String(), retrieval.CandidateID.String(), retrieval.DownloadClient.ID.String(), generation, filename, now.UTC(), packageIdentity[:], round.ID.String(), roundSlot); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_attempted_releases(workflow_id,candidate_id,first_job_id,created_at) VALUES($1,$2,$3,$4)`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String(), jobID.String(), now.UTC()); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_submitted_packages(workflow_id,package_sha256,first_job_id,created_at) VALUES($1,$2,$3,$4)`, retrieval.Workflow.ID.String(), packageIdentity[:], jobID.String(), now.UTC()); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='submitting',grab_attempt_id=$2,revision=revision+1,updated_at=$3 WHERE id=$1 AND revision=$4`, retrieval.Workflow.ID.String(), jobID.String(), now.UTC(), revision); err != nil {
		return SubmissionIntent{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'submitting','selected NZB validated','worker',$4)`, retrieval.Workflow.ID.String(), revision+1, current, now.UTC()); err != nil {
		return SubmissionIntent{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return SubmissionIntent{}, err
	}
	return SubmissionIntent{JobID: jobID, Filename: filename, State: "submitting", ShouldSubmit: true}, nil
}
