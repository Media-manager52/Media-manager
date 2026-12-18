package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) ConfirmPlexScan(ctx context.Context, scan PlexScanContext, confirmations []PlexConfirmation, now time.Time) error {
	if len(confirmations) != len(scan.Versions) {
		return errors.New("Plex confirmation count does not match publication")
	}
	byPath := make(map[string]PlexConfirmation, len(confirmations))
	for _, confirmation := range confirmations {
		byPath[filepath.Clean(confirmation.Path)] = confirmation
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var scanState string
	var scanRevision, workflowRevision int64
	var workflowState workflows.State
	if err := transaction.QueryRow(ctx, `SELECT request.state,request.revision,workflow.state,workflow.revision
		FROM plex_scan_requests request JOIN workflows workflow ON workflow.id=request.workflow_id
		WHERE request.id=$1 FOR UPDATE OF request,workflow`, scan.ID.String()).Scan(&scanState, &scanRevision, &workflowState, &workflowRevision); err != nil {
		return err
	}
	if scanState != "polling" || workflowState != workflows.StatePlexScanning || uint64(scanRevision) != scan.Revision {
		return ErrConcurrentModification
	}
	var companionsReady bool
	if err := transaction.QueryRow(ctx, `SELECT NOT EXISTS(
		SELECT 1 FROM library_link_companions companion
		JOIN library_link_versions version ON version.id=companion.link_version_id
		JOIN plex_scan_requests request ON request.id=$1
		WHERE version.workflow_id=request.workflow_id AND version.altmount_job_id=request.altmount_job_id AND companion.state<>'verified'
	)`, scan.ID.String()).Scan(&companionsReady); err != nil {
		return err
	}
	if !companionsReady {
		return errors.New("subtitle companions have not completed the Plex verification lifecycle")
	}
	type displacedVersion struct {
		ID         uuid.UUID
		Generation int
	}
	var displaced []displacedVersion
	rows, err := transaction.Query(ctx, `SELECT old.id::text,old.generation
		FROM library_link_versions old
		JOIN workflows old_workflow ON old_workflow.id=old.workflow_id
		JOIN workflows current_workflow ON current_workflow.id=$1
		WHERE old.state='current' AND old.altmount_job_id<>(SELECT altmount_job_id FROM plex_scan_requests WHERE id=$2)
		  AND ((old_workflow.media_id=current_workflow.media_id AND old_workflow.variant=current_workflow.variant AND old_workflow.edition=current_workflow.edition)
		    -- An AltMount repair also retires the broken file it replaces, which
		    -- can belong to another scope (an episode inside a season pack).
		    OR old.id IN (SELECT broken_link_version_id FROM altmount_repairs WHERE repair_workflow_id=$1 AND state='open'))
		FOR UPDATE OF old`, scan.Workflow.ID.String(), scan.ID.String())
	if err != nil {
		return err
	}
	for rows.Next() {
		var idText string
		var generation int
		if err := rows.Scan(&idText, &generation); err != nil {
			rows.Close()
			return err
		}
		parsed, _ := uuid.Parse(idText)
		displaced = append(displaced, displacedVersion{ID: parsed, Generation: generation})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, old := range displaced {
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE id=$1`, old.ID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='displaced',displaced_at=$2 WHERE link_version_id=$1 AND state='current'`, old.ID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=NULL WHERE current_version_id=$1`, old.ID.String()); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"version_id": old.ID.String()})
		if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'link_version',$2,$3,'library.displaced_remove_requested',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), old.ID.String(), old.Generation, string(payload), now.UTC()); err != nil {
			return err
		}
	}
	for _, version := range scan.Versions {
		confirmation, exists := byPath[filepath.Clean(version.PlexVisiblePath)]
		if !exists {
			return errors.New("Plex omitted a planned path")
		}
		var linkID string
		if err := transaction.QueryRow(ctx, `SELECT library_link_id::text FROM library_link_versions WHERE id=$1 FOR UPDATE`, version.VersionID.String()).Scan(&linkID); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions companion SET state='displaced',displaced_at=$3 FROM library_link_versions old WHERE companion.link_version_id=old.id AND old.library_link_id=$1 AND old.state='current' AND old.id<>$2 AND companion.state='current'`, linkID, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='displaced',displaced_at=$2 WHERE library_link_id=$1 AND state='current' AND id<>$3`, linkID, now.UTC(), version.VersionID.String()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_versions SET state='current',verified_at=COALESCE(verified_at,$2) WHERE id=$1`, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_link_companions SET state='current',verified_at=COALESCE(verified_at,$2) WHERE link_version_id=$1 AND state='verified'`, version.VersionID.String(), now.UTC()); err != nil {
			return err
		}
		if _, err := transaction.Exec(ctx, `UPDATE library_links SET current_version_id=$2 WHERE id=$1`, linkID, version.VersionID.String()); err != nil {
			return err
		}
		namespace, value := splitPlexGUID(confirmation.ProviderGUID)
		digest := sha256.Sum256([]byte(confirmation.RatingKey + "\x00" + confirmation.Path + "\x00" + confirmation.ProviderGUID))
		if _, err := transaction.Exec(ctx, `INSERT INTO plex_confirmations(id,scan_request_id,link_version_id,plex_instance_id,plex_item_key,provider_namespace,provider_value,observed_path,evidence_sha256,confirmed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(link_version_id,plex_instance_id) DO NOTHING`, uuid.NewV7().String(), scan.ID.String(), version.VersionID.String(), scan.Integration.ID.String(), confirmation.RatingKey, namespace, value, confirmation.Path, digest[:], now.UTC()); err != nil {
			return err
		}
	}
	if _, err := store.planAdoptedUpgradeDisplacements(ctx, transaction, scan.Workflow.ID, now); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE altmount_repairs SET state='repaired',resolved_at=$2,detail='replacement confirmed in Plex; the old file was retired'
		WHERE repair_workflow_id=$1 AND state='open' AND broken_link_version_id IS NOT NULL`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	// A broken symlink Media Manager did not publish is removed by the worker
	// once the replacement is confirmed, and only if it still points at the
	// corrupted AltMount file.
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		SELECT gen_random_uuid(),'altmount_repair',repair.id,1,'library.unmanaged_broken_remove_requested',json_build_object('repair_id',repair.id::text),$2,$2
		FROM altmount_repairs repair WHERE repair.repair_workflow_id=$1 AND repair.state='open' AND repair.unmanaged_root_id IS NOT NULL
		ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	command, err := transaction.Exec(ctx, `UPDATE plex_scan_requests SET state='confirmed',revision=revision+1,completed_at=$2,last_polled_at=$2 WHERE id=$1 AND state='polling' AND revision=$3`, scan.ID.String(), now.UTC(), scanRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	command, err = transaction.Exec(ctx, `UPDATE workflows SET state='plex_confirmed',revision=revision+1,updated_at=$2,terminal_at=$2,attention_code=NULL,attention_detail=NULL WHERE id=$1 AND state='plex_scanning' AND revision=$3`, scan.Workflow.ID.String(), now.UTC(), workflowRevision)
	if err != nil {
		return err
	}
	if command.RowsAffected() != 1 {
		return ErrConcurrentModification
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'plex_scanning','plex_confirmed','Plex confirmed every expected identity and path','worker',$3) ON CONFLICT DO NOTHING`, scan.Workflow.ID.String(), workflowRevision+1, now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds round SET state='plex_confirmed',closed_at=$2,close_reason='exact Plex identity and path confirmed'
		FROM plex_scan_requests scan WHERE scan.id=$3 AND round.workflow_id=$1 AND round.id=(SELECT job.round_id FROM altmount_jobs job WHERE job.id=scan.altmount_job_id)
		AND round.state IN ('open','exhausted')`, scan.Workflow.ID.String(), now.UTC(), scan.ID.String()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, scan.Workflow.ID.String(), now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at)
		SELECT $1,'workflow',$2,$3,'seerr.status_sync_requested',$4,$5,$5
		WHERE EXISTS(SELECT 1 FROM seerr_request_workflows WHERE workflow_id=$2)
		-- Single-episode workflows are dispatched from a season workflow without
		-- their own request provenance; the request tracking that season still
		-- needs availability feedback for each confirmed episode.
		OR EXISTS(
			SELECT 1 FROM workflows episode
			JOIN workflows season ON season.media_id=episode.media_id AND season.edition=episode.edition
			  AND season.variant LIKE 'season:%' AND season.variant NOT LIKE '%:episode:%'
			  AND episode.variant LIKE season.variant || ':episode:%'
			JOIN seerr_request_workflows provenance ON provenance.workflow_id=season.id
			WHERE episode.id=$2
		)
		ON CONFLICT DO NOTHING`, uuid.NewV7().String(), scan.Workflow.ID.String(), workflowRevision+1, seerrStatusEventPayload(scan.Workflow.ID), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func splitPlexGUID(guid string) (string, string) {
	parts := strings.SplitN(strings.TrimSpace(guid), "://", 2)
	if len(parts) != 2 {
		return "unknown", guid
	}
	return strings.ToLower(parts[0]), parts[1]
}
