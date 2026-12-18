package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/workflows"
)

type RetrievalContext struct {
	Workflow           workflows.Workflow
	Variant            string
	CandidateID        uuid.UUID
	NativeID           string
	DownloadLocatorRef string
	ReleaseTitle       string
	Indexer            Integration
	DownloadClient     Integration
}
type SubmissionIntent struct {
	JobID            uuid.UUID
	Filename         string
	State            string
	ExternalQueueID  *int64
	ShouldSubmit     bool
	DuplicatePackage bool
	NextCandidateID  *uuid.UUID
}

const maxDuplicatePackageSkips = 4

func (store *Store) LoadRetrievalContext(ctx context.Context, workflowID, candidateID uuid.UUID) (RetrievalContext, error) {
	var result RetrievalContext
	var workflowText, clientText, indexerText string
	var attemptText *string
	var revision int64
	err := store.Pool.QueryRow(ctx, `SELECT w.id::text,w.state,w.revision,w.variant,w.download_client_id::text,w.grab_attempt_id::text,c.id::text,c.native_key,c.download_locator_ref,c.title,c.indexer_instance_id::text FROM workflows w JOIN release_candidates c ON c.workflow_id=w.id WHERE w.id=$1 AND c.id=$2 AND w.selected_release_id=c.id`, workflowID.String(), candidateID.String()).Scan(&workflowText, &result.Workflow.State, &revision, &result.Variant, &clientText, &attemptText, &workflowText, &result.NativeID, &result.DownloadLocatorRef, &result.ReleaseTitle, &indexerText)
	if errors.Is(err, pgx.ErrNoRows) {
		return RetrievalContext{}, ErrNotFound
	}
	if err != nil {
		return RetrievalContext{}, err
	}
	result.Workflow.ID = workflowID
	result.Workflow.Revision = uint64(revision)
	result.CandidateID = candidateID
	result.Workflow.DownloadClientID, _ = uuid.Parse(clientText)
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return RetrievalContext{}, parseErr
		}
		result.Workflow.GrabAttemptID = &parsed
	}
	indexerID, _ := uuid.Parse(indexerText)
	result.Indexer, err = store.Integration(ctx, indexerID)
	if err != nil {
		return RetrievalContext{}, err
	}
	result.DownloadClient, err = store.Integration(ctx, result.Workflow.DownloadClientID)
	return result, err
}

// RecordPreSubmissionRejection records a release whose NZB package was
// rejected by the pre-flight screen before any AltMount submission intent
// existed. No job row and no round slot are consumed: the exact release is
// excluded and the next candidate is searched immediately, so zip/tar/ISO
// packages can never spend one of a round's two download attempts.
func (store *Store) RecordPreSubmissionRejection(ctx context.Context, retrieval RetrievalContext, failureCode, detail string, now time.Time) error {
	if strings.TrimSpace(detail) == "" {
		detail = "release package rejected before AltMount submission"
	}
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var indexerText, nativeKey string
	err = transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,candidate.indexer_instance_id::text,candidate.native_key
		FROM workflows workflow
		JOIN release_candidates candidate ON candidate.workflow_id=workflow.id
		WHERE workflow.id=$1 AND candidate.id=$2 AND workflow.selected_release_id=candidate.id
		FOR UPDATE OF workflow`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String()).Scan(&state, &revision, &indexerText, &nativeKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if state != workflows.StateCandidateSelected || uint64(revision) != retrieval.Workflow.Revision {
		return transaction.Commit(ctx)
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_release_exclusions(workflow_id,candidate_id,indexer_instance_id,native_key,verification_id,failure_kind,reason,created_at)
		VALUES($1,$2,$3,$4,NULL,$5,$6,$7)
		ON CONFLICT(workflow_id,indexer_instance_id,native_key) DO NOTHING`, retrieval.Workflow.ID.String(), retrieval.CandidateID.String(), indexerText, nativeKey, failureCode, detail, now.UTC()); err != nil {
		return err
	}
	newRevision := revision + 1
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='waiting',selected_release_id=NULL,revision=$2,updated_at=$3,attention_code=NULL,attention_detail=$4 WHERE id=$1 AND revision=$5`, retrieval.Workflow.ID.String(), newRevision, now.UTC(), detail, revision); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'waiting',$4,'worker',$5)`, retrieval.Workflow.ID.String(), newRevision, state, detail, now.UTC()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"workflow_id": retrieval.Workflow.ID.String(), "reason": "release package rejected before submission; exact release excluded without spending a round slot", "reuse_recent_answer": true})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		VALUES($1,'workflow',$2,$3,'workflow.search_requested',$4,$5,$5)`, uuid.NewV7().String(), retrieval.Workflow.ID.String(), newRevision, string(payload), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
