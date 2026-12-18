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

func (store *Store) GetWorkflow(ctx context.Context, id uuid.UUID) (workflows.Workflow, error) {
	var workflow workflows.Workflow
	var idText, mediaText, rootText, profileText string
	var clientText *string
	var selectedText, attemptText *string
	var revision int64
	err := store.Pool.QueryRow(ctx, `SELECT id::text,media_id::text,state,root_id::text,quality_profile_id::text,download_client_id::text,selected_release_id::text,grab_attempt_id::text,revision,created_at,updated_at,COALESCE(attention_code,''),COALESCE(attention_detail,''),EXISTS(SELECT 1 FROM workflow_release_exclusions exclusion WHERE exclusion.workflow_id=workflows.id) FROM workflows WHERE id=$1`, id.String()).Scan(&idText, &mediaText, &workflow.State, &rootText, &profileText, &clientText, &selectedText, &attemptText, &revision, &workflow.CreatedAt, &workflow.UpdatedAt, &workflow.AttentionCode, &workflow.AttentionDetail, &workflow.ReleaseAttemptFailed)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrNotFound
	}
	if err != nil {
		return workflows.Workflow{}, err
	}
	workflow.ID, _ = uuid.Parse(idText)
	workflow.MediaID, _ = uuid.Parse(mediaText)
	workflow.RootID, _ = uuid.Parse(rootText)
	workflow.QualityProfileID, _ = uuid.Parse(profileText)
	if clientText != nil {
		workflow.DownloadClientID, _ = uuid.Parse(*clientText)
	}
	workflow.Revision = uint64(revision)
	if selectedText != nil {
		parsed, parseErr := uuid.Parse(*selectedText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.SelectedRelease = &parsed
	}
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.GrabAttemptID = &parsed
	}
	return workflow, nil
}

func (store *Store) TransitionWorkflow(ctx context.Context, id uuid.UUID, expectedRevision uint64, to workflows.State, reason, actor string, now time.Time) (workflows.Workflow, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return workflows.Workflow{}, err
	}
	defer transaction.Rollback(ctx)
	var workflow workflows.Workflow
	var idText, mediaText, rootText, profileText string
	var clientText *string
	var selectedText, attemptText *string
	var revision int64
	if err := transaction.QueryRow(ctx, `SELECT id::text,media_id::text,state,root_id::text,quality_profile_id::text,download_client_id::text,selected_release_id::text,grab_attempt_id::text,revision,created_at,updated_at FROM workflows WHERE id=$1 FOR UPDATE`, id.String()).Scan(&idText, &mediaText, &workflow.State, &rootText, &profileText, &clientText, &selectedText, &attemptText, &revision, &workflow.CreatedAt, &workflow.UpdatedAt); errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrNotFound
	} else if err != nil {
		return workflows.Workflow{}, err
	}
	if uint64(revision) != expectedRevision {
		return workflows.Workflow{}, ErrConcurrentModification
	}
	workflow.ID, _ = uuid.Parse(idText)
	workflow.MediaID, _ = uuid.Parse(mediaText)
	workflow.RootID, _ = uuid.Parse(rootText)
	workflow.QualityProfileID, _ = uuid.Parse(profileText)
	if clientText != nil {
		workflow.DownloadClientID, _ = uuid.Parse(*clientText)
	}
	workflow.Revision = uint64(revision)
	if selectedText != nil {
		parsed, parseErr := uuid.Parse(*selectedText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.SelectedRelease = &parsed
	}
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.GrabAttemptID = &parsed
	}
	transition, err := workflow.Transition(to, reason, actor, now)
	if err != nil {
		return workflows.Workflow{}, err
	}
	command, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=$3,updated_at=$4,terminal_at=CASE WHEN $2 IN ('plex_confirmed','cancelled') THEN $4 ELSE terminal_at END WHERE id=$1 AND revision=$5`, id.String(), workflow.State, int64(workflow.Revision), workflow.UpdatedAt, revision)
	if err != nil {
		return workflows.Workflow{}, err
	}
	if command.RowsAffected() != 1 {
		return workflows.Workflow{}, ErrConcurrentModification
	}
	if workflow.State == workflows.StateCancelled {
		if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds SET state='cancelled',closed_at=$2,close_reason=$3 WHERE workflow_id=$1 AND state='open'`, id.String(), now.UTC(), reason); err != nil {
			return workflows.Workflow{}, err
		}
		if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, id.String(), now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, id.String(), int64(workflow.Revision), transition.From, transition.To, transition.Reason, transition.Actor, transition.At); err != nil {
		return workflows.Workflow{}, err
	}
	payload, _ := json.Marshal(map[string]any{"from": transition.From, "to": transition.To})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'workflow.transitioned',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), id.String(), int64(workflow.Revision), string(payload), now.UTC()); err != nil {
		return workflows.Workflow{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return workflows.Workflow{}, err
	}
	return workflow, nil
}
