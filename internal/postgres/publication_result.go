package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) MarkPublicationPublishing(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &attemptText); err != nil {
		return err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return ErrConcurrentModification
	}
	if state == workflows.StatePublishing {
		return transaction.Commit(ctx)
	}
	if state != workflows.StateVerifying {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='publishing' WHERE workflow_id=$1 AND altmount_job_id=$2 AND state='planned'`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='publishing' FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state='planned'`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='publishing',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'verifying','publishing','publication preflight passed','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// plexConfirmationWindow is how long one scan request may poll Plex for exact
// identity and path confirmation before it times out.
const plexConfirmationWindow = 20 * time.Minute

func (store *Store) CompletePublication(ctx context.Context, workflowID, jobID uuid.UUID, now time.Time) (uuid.UUID, error) {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return uuid.UUID{}, err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var plexInstanceID *string
	var plexLibraryID string
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT workflow.state,workflow.revision,workflow.grab_attempt_id::text,root.plex_instance_id::text,COALESCE(root.plex_library_id,'') FROM workflows workflow JOIN library_roots root ON root.id=workflow.root_id WHERE workflow.id=$1 FOR UPDATE OF workflow`, workflowID.String()).Scan(&state, &revision, &attemptText, &plexInstanceID, &plexLibraryID); err != nil {
		return uuid.UUID{}, err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return uuid.UUID{}, ErrConcurrentModification
	}
	if state == workflows.StatePlexScanning {
		var existing string
		if err := transaction.QueryRow(ctx, `SELECT id::text FROM plex_scan_requests WHERE workflow_id=$1 AND altmount_job_id=$2 ORDER BY requested_at DESC LIMIT 1`, workflowID.String(), jobID.String()).Scan(&existing); err != nil {
			return uuid.UUID{}, err
		}
		parsed, _ := uuid.Parse(existing)
		return parsed, transaction.Commit(ctx)
	}
	if state != workflows.StatePublishing || plexInstanceID == nil || plexLibraryID == "" {
		return uuid.UUID{}, ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='verified',verified_at=$3 WHERE workflow_id=$1 AND altmount_job_id=$2 AND state IN ('planned','publishing')`, workflowID.String(), jobID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='verified',verified_at=$3 FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state IN ('planned','publishing')`, workflowID.String(), jobID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	scanID := uuid.NewV7()
	deadline := now.UTC().Add(plexConfirmationWindow)
	if _, err := transaction.Exec(ctx, `INSERT INTO plex_scan_requests(id,workflow_id,altmount_job_id,plex_instance_id,plex_library_id,import_generation,state,revision,poll_attempts,requested_at,deadline_at) VALUES($1,$2,$3,$4,$5,$6,'planned',1,0,$7,$8)`, scanID.String(), workflowID.String(), jobID.String(), *plexInstanceID, plexLibraryID, revision+1, now.UTC(), deadline); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='plex_scanning',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'publishing','plex_scanning','library links verified; requesting Plex scan','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	payload, _ := json.Marshal(map[string]string{"scan_request_id": scanID.String(), "workflow_id": workflowID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'plex_scan',$2,1,'plex.scan_requested',$3,$4,$4)`, uuid.NewV7().String(), scanID.String(), string(payload), now.UTC()); err != nil {
		return uuid.UUID{}, err
	}
	return scanID, transaction.Commit(ctx)
}

func (store *Store) FailPublication(ctx context.Context, workflowID, jobID uuid.UUID, detail string, now time.Time) error {
	if len(detail) > 1000 {
		detail = dbcore.TruncateText(detail, 1000)
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &attemptText); err != nil {
		return err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return transaction.Commit(ctx)
	}
	if state == workflows.StateNeedsAttention {
		return transaction.Commit(ctx)
	}
	if state != workflows.StateImportComplete && state != workflows.StateVerifying && state != workflows.StatePublishing {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='quarantined' WHERE workflow_id=$1 AND altmount_job_id=$2 AND state IN ('planned','publishing')`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='quarantined' FROM library_link_versions version WHERE companion.link_version_id=version.id AND version.workflow_id=$1 AND version.altmount_job_id=$2 AND companion.state IN ('planned','publishing')`, workflowID.String(), jobID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='needs_attention',revision=revision+1,updated_at=$2,attention_code='publication_failed',attention_detail=$3 WHERE id=$1`, workflowID.String(), now.UTC(), detail); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'needs_attention',$4,'worker',$5)`, workflowID.String(), revision+1, state, detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// releaseToken derives the durable, deterministic filename token for a
// selected release. It embeds the full release UUID because the leading bytes
// of a UUIDv7 are a timestamp: truncating them would make two releases selected
// around the same time share a token and collide during an upgrade.
func releaseToken(releaseID uuid.UUID) string {
	return "MM-" + strings.ReplaceAll(releaseID.String(), "-", "")
}
