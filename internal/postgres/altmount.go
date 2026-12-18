package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

type AltMountPhase string

const (
	AltMountPhaseQueued         AltMountPhase = "queued"
	AltMountPhasePaused         AltMountPhase = "paused"
	AltMountPhaseProcessing     AltMountPhase = "processing"
	AltMountPhaseStreamingReady AltMountPhase = "streaming_ready"
	AltMountPhaseFailed         AltMountPhase = "failed"
	AltMountPhaseNeedsAttention AltMountPhase = "needs_attention"
)

type AltMountQueueObservation struct {
	Status     string
	Stage      string
	Percentage *int
	UpdatedAt  time.Time
	Payload    []byte
}

type AltMountOutputFile struct {
	RelativePath string
	Size         int64
}

type AltMountInventory struct {
	LocalRelative string
	Digest        string
	Files         []AltMountOutputFile
}

type AltMountJobContext struct {
	JobID               uuid.UUID
	Workflow            workflows.Workflow
	Variant             string
	CandidateID         uuid.UUID
	UploadName          string
	JobState            string
	ErrorCode           string
	ErrorDetail         string
	SubmissionStartedAt time.Time
	ExternalQueueID     *int64
	JobRevision         uint64
	AttemptGeneration   int
	CurrentAttemptID    *uuid.UUID
	Client              Integration
	Root                LibraryRoot
	Media               catalog.MediaItem
	ReleaseObservation  releases.Observation
	// AutoRetryCount is how many times Media Manager already asked AltMount
	// to retry this job; AutoRetryDueAt is when the next retry may be asked
	// (nil when none is planned).
	AutoRetryCount int
	AutoRetryDueAt *time.Time
}

func (store *Store) LoadAltMountJob(ctx context.Context, jobID uuid.UUID) (AltMountJobContext, error) {
	var result AltMountJobContext
	var workflowText, candidateText, clientText, rootText, mediaText string
	var currentAttemptText *string
	var jobRevision, workflowRevision, mediaRevision int64
	var year *int16
	err := store.Pool.QueryRow(ctx, `SELECT j.workflow_id::text,j.candidate_id::text,j.upload_name,j.state,j.submission_started_at,j.external_queue_id,j.revision,j.attempt_generation,w.state,w.revision,w.variant,w.download_client_id::text,w.root_id::text,w.media_id::text,w.grab_attempt_id::text,m.kind,m.title,m.year,m.revision,m.created_at,m.updated_at,COALESCE(j.error_code,''),COALESCE(j.error_detail,''),j.auto_retry_count,j.auto_retry_due_at FROM altmount_jobs j JOIN workflows w ON w.id=j.workflow_id JOIN media_items m ON m.id=w.media_id WHERE j.id=$1`, jobID.String()).Scan(&workflowText, &candidateText, &result.UploadName, &result.JobState, &result.SubmissionStartedAt, &result.ExternalQueueID, &jobRevision, &result.AttemptGeneration, &result.Workflow.State, &workflowRevision, &result.Variant, &clientText, &rootText, &mediaText, &currentAttemptText, &result.Media.Kind, &result.Media.Title, &year, &mediaRevision, &result.Media.CreatedAt, &result.Media.UpdatedAt, &result.ErrorCode, &result.ErrorDetail, &result.AutoRetryCount, &result.AutoRetryDueAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AltMountJobContext{}, ErrNotFound
	}
	if err != nil {
		return AltMountJobContext{}, err
	}
	result.JobID = jobID
	result.CandidateID, _ = uuid.Parse(candidateText)
	var releaseFacts []byte
	err = store.Pool.QueryRow(ctx, `SELECT o.title,o.parse_version,o.normalized_facts FROM release_candidates c JOIN release_observations o ON o.id=c.observation_id WHERE c.id=$1 AND c.workflow_id=$2`, candidateText, workflowText).Scan(&result.ReleaseObservation.Title, &result.ReleaseObservation.ParseVersion, &releaseFacts)
	if err != nil {
		return AltMountJobContext{}, err
	}
	if err = json.Unmarshal(releaseFacts, &result.ReleaseObservation.Facts); err != nil {
		return AltMountJobContext{}, err
	}
	result.Workflow.ID, _ = uuid.Parse(workflowText)
	result.Workflow.DownloadClientID, _ = uuid.Parse(clientText)
	result.Workflow.RootID, _ = uuid.Parse(rootText)
	result.Workflow.MediaID, _ = uuid.Parse(mediaText)
	result.Workflow.Revision = uint64(workflowRevision)
	result.JobRevision = uint64(jobRevision)
	if currentAttemptText != nil {
		parsed, parseErr := uuid.Parse(*currentAttemptText)
		if parseErr != nil {
			return AltMountJobContext{}, parseErr
		}
		result.CurrentAttemptID = &parsed
		result.Workflow.GrabAttemptID = &parsed
	}
	result.Media.ID = result.Workflow.MediaID
	result.Media.Revision = uint64(mediaRevision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.Media.Identities, err = store.Identities(ctx, result.Media.ID)
	if err != nil {
		return AltMountJobContext{}, err
	}
	// Runtime and original-language metadata drive output checks for every
	// release, not only OldBoys. A missing row is not an error.
	result.Media.Metadata, err = store.metadata(ctx, result.Media.ID)
	if err != nil {
		return AltMountJobContext{}, err
	}
	result.Client, err = store.Integration(ctx, result.Workflow.DownloadClientID)
	if err != nil {
		return AltMountJobContext{}, err
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return AltMountJobContext{}, err
	}
	for _, root := range roots {
		if root.ID == result.Workflow.RootID {
			result.Root = root
			break
		}
	}
	if result.Root.ID == (uuid.UUID{}) {
		return AltMountJobContext{}, ErrNotFound
	}
	return result, nil
}

func (store *Store) AttachRecoveredQueue(ctx context.Context, job AltMountJobContext, queueID int64, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var workflowText string
	var existingQueueID *int64
	var jobRevision int64
	if err := transaction.QueryRow(ctx, `SELECT workflow_id::text,external_queue_id,revision FROM altmount_jobs WHERE id=$1 FOR UPDATE`, job.JobID.String()).Scan(&workflowText, &existingQueueID, &jobRevision); err != nil {
		return err
	}
	if uint64(jobRevision) != job.JobRevision {
		return transaction.Commit(ctx)
	}
	if existingQueueID != nil && *existingQueueID != queueID {
		return ErrConcurrentModification
	}
	nextJobRevision := jobRevision
	if existingQueueID == nil {
		if err := transaction.QueryRow(ctx, `UPDATE altmount_jobs SET external_queue_id=$2,state='queued',last_reconciled_at=$3,revision=revision+1 WHERE id=$1 AND revision=$4 RETURNING revision`, job.JobID.String(), queueID, now.UTC(), jobRevision).Scan(&nextJobRevision); err != nil {
			return err
		}
	}
	var current workflows.State
	var revision int64
	var currentAttempt *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowText).Scan(&current, &revision, &currentAttempt); err != nil {
		return err
	}
	if currentAttempt == nil || *currentAttempt != job.JobID.String() {
		return transaction.Commit(ctx)
	}
	if current == workflows.StateTransportUnknown {
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='queued',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowText, now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'queued','recovered AltMount queue identity','worker',$4)`, workflowText, revision+1, current, now.UTC()); err != nil {
			return err
		}
	} else if current != workflows.StateQueued {
		return ErrConcurrentModification
	}
	if existingQueueID == nil {
		payload, _ := json.Marshal(map[string]string{"job_id": job.JobID.String(), "workflow_id": job.Workflow.ID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'altmount_job',$2,$3,'altmount.reconcile_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), job.JobID.String(), nextJobRevision, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
