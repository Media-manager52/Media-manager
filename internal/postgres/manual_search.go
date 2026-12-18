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

func (store *Store) RequestWorkflowSearch(ctx context.Context, workflowID uuid.UUID, adoptedReplacementConfirmation string, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var attentionCode, mediaText, variant string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,COALESCE(attention_code,''),media_id::text,variant FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &attentionCode, &mediaText, &variant); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if state == workflows.StateSearching {
		return transaction.Commit(ctx)
	}
	if state != workflows.StateMonitored && state != workflows.StateWaiting && state != workflows.StateNeedsAttention && state != workflows.StateHeld {
		return refuse("workflow_not_searchable", "workflow cannot be searched from its current state", "Only monitored, waiting, held and needs_attention workflows can be searched; read available_actions on GET /api/v1/workflows/{id}.")
	}
	var exhaustedRound, retryDiscovery, currentOpenRound bool
	if err := transaction.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM acquisition_rounds exhausted WHERE exhausted.workflow_id=$1 AND exhausted.state='exhausted'
		  AND NOT EXISTS(SELECT 1 FROM acquisition_rounds open_round WHERE open_round.workflow_id=$1 AND open_round.state='open')),
		EXISTS(SELECT 1 FROM workflow_retry_discovery WHERE workflow_id=$1 AND state IN ('waiting','ready')),
		EXISTS(SELECT 1 FROM acquisition_rounds round JOIN workflows workflow ON workflow.id=round.workflow_id
		  JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
		  WHERE round.workflow_id=$1 AND round.state='open' AND `+roundPolicyCurrentSQL("round", "profile")+`)`, workflowID.String()).Scan(&exhaustedRound, &retryDiscovery, &currentOpenRound); err != nil {
		return err
	}
	if exhaustedRound || retryDiscovery && !currentOpenRound {
		return refuse("round_exhausted", "the acquisition round is exhausted; wait for a new eligible release and use the owner start-next-round action", "Paced discovery keeps looking. When available_actions shows open_next_round or open_round_from_known as available, call that instead of search.")
	}
	var indexerAvailable bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM integration_instances i WHERE i.enabled AND i.config->'mode_verified'='true'::jsonb AND (i.kind='newznab' OR (i.kind='oldboys' AND EXISTS(SELECT 1 FROM media_metadata WHERE media_id=$1 AND data->>'original_language'='da') AND EXISTS(SELECT 1 FROM oldboys_credentials c WHERE (i.config->>'credentials_updated_at')::timestamptz=c.updated_at))))`, mediaText).Scan(&indexerAvailable); err != nil {
		return err
	}
	if !indexerAvailable {
		return refuse("no_commissioned_indexer", "search requires at least one commissioned indexer for this media", "Commission and enable an indexer that serves this media (GET /api/v1/settings/integrations).")
	}
	if retryDiscovery && currentOpenRound {
		// Legacy policy restorations could leave discovery attached to an older
		// exhausted round. Retire that schedule, preserving its failure history.
		var activeJob bool
		if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_jobs WHERE workflow_id=$1
			AND state IN ('intent','submitting','transport_unknown','queued','processing','streaming_ready','cancel_requested'))`, workflowID.String()).Scan(&activeJob); err != nil {
			return err
		}
		if activeJob {
			return refuse("altmount_job_active", "recover the active AltMount job before searching again", "Wait for the AltMount job to settle, or use reconcile_altmount when the workflow needs attention.")
		}
		if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,
			rescan_generation=rescan_generation+1,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2
			WHERE workflow_id=$1 AND state IN ('waiting','ready')`, workflowID.String(), now.UTC()); err != nil {
			return err
		}
	}
	type failedOutput struct {
		candidateID, indexerID uuid.UUID
		nativeKey, reason      string
	}
	var outputFailure *failedOutput
	if state == workflows.StateNeedsAttention {
		if infrastructureAttentionCode(attentionCode) || attentionCode == "altmount_submission_rejected" {
			return refuse("altmount_recovery_required", "workflow needs owner recovery of the current AltMount job before another search can start", "Use reconcile_altmount (POST /api/v1/workflows/{id}/reconcile-altmount) to continue the same job.")
		}
		switch attentionCode {
		case "plex_timeout", "publication_failed", "seerr_snapshot_changed", "seerr_request_revoked":
			return refuse("owner_recovery_required", "workflow needs owner recovery before another search can start", "Read attention_code on the workflow and use the matching recovery action from available_actions.")
		}
		var publicationStarted bool
		if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM library_link_versions WHERE workflow_id=$1 AND state IN ('publishing','verified','current','quarantined'))`, workflowID.String()).Scan(&publicationStarted); err != nil {
			return err
		}
		if publicationStarted {
			return refuse("publication_started", "workflow publication already started; recover or verify the existing links instead of searching again", "Use reconfirm_plex or reconcile_altmount for the existing links instead of searching.")
		}
		var jobState, jobText, candidateText, indexerText, nativeKey, detail string
		var roundSlot, roundLimit int
		var packageIdentity []byte
		err := transaction.QueryRow(ctx, `SELECT job.state,job.id::text,job.round_slot,round.attempt_limit_snapshot,candidate.id::text,candidate.indexer_instance_id::text,candidate.native_key,COALESCE(job.error_detail,''),job.nzb_package_sha256
			FROM workflows workflow
			JOIN altmount_jobs job ON job.id=workflow.grab_attempt_id
			JOIN acquisition_rounds round ON round.id=job.round_id AND round.workflow_id=workflow.id
			JOIN release_candidates candidate ON candidate.id=job.candidate_id AND candidate.workflow_id=workflow.id AND candidate.id=workflow.selected_release_id
			WHERE workflow.id=$1
			FOR UPDATE OF job,round`, workflowID.String()).Scan(&jobState, &jobText, &roundSlot, &roundLimit, &candidateText, &indexerText, &nativeKey, &detail, &packageIdentity)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && jobState == "needs_attention" {
			if roundSlot >= roundLimit {
				return refuse("round_attempt_limit_reached", "acquisition round attempt limit reached; failed output remains available for owner review", "Wait for paced discovery to find a new eligible release, then open the next round.")
			}
			candidateID, candidateErr := uuid.Parse(candidateText)
			if candidateErr != nil {
				return candidateErr
			}
			indexerID, indexerErr := uuid.Parse(indexerText)
			if indexerErr != nil {
				return indexerErr
			}
			detail = strings.TrimSpace(detail)
			if detail == "" {
				detail = "completed AltMount output did not satisfy release requirements"
			}
			if len(detail) > 1000 {
				detail = dbcore.TruncateText(detail, 1000)
			}
			outputFailure = &failedOutput{candidateID: candidateID, indexerID: indexerID, nativeKey: nativeKey, reason: detail}
			if len(packageIdentity) == 32 {
				if _, err := transaction.Exec(ctx, `INSERT INTO workflow_package_exclusions(workflow_id,package_sha256,job_id,candidate_id,failure_kind,reason,created_at)
					VALUES($1,$2,$3,$4,'output_verification',$5,$6) ON CONFLICT(workflow_id,package_sha256) DO NOTHING`, workflowID.String(), packageIdentity, jobText, candidateText, detail, now.UTC()); err != nil {
					return err
				}
			}
		}
	}
	type adoptedCurrent struct {
		id                  string
		destinationRelative string
		size, modtimeNS     int64
		authorized          bool
	}
	rows, err := transaction.Query(ctx, `SELECT adopted.id::text,adopted.destination_relative,adopted.source_size,adopted.source_modtime_ns,
		EXISTS(SELECT 1 FROM adopted_replacement_authorizations replacement_auth WHERE replacement_auth.workflow_id=$1 AND replacement_auth.adopted_file_id=adopted.id AND replacement_auth.destination_relative=adopted.destination_relative AND replacement_auth.source_size=adopted.source_size AND replacement_auth.source_modtime_ns=adopted.source_modtime_ns)
		FROM adopted_files adopted WHERE adopted.media_id=$2 AND adopted.variant=$3 AND adopted.state='current'
		  AND (SELECT edition FROM workflows WHERE id=$1)='standard' ORDER BY adopted.id FOR UPDATE`, workflowID.String(), mediaText, variant)
	if err != nil {
		return err
	}
	var adoptedFiles []adoptedCurrent
	missingAuthorization := false
	for rows.Next() {
		var item adoptedCurrent
		if err := rows.Scan(&item.id, &item.destinationRelative, &item.size, &item.modtimeNS, &item.authorized); err != nil {
			rows.Close()
			return err
		}
		missingAuthorization = missingAuthorization || !item.authorized
		adoptedFiles = append(adoptedFiles, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if missingAuthorization {
		if adoptedReplacementConfirmation != AdoptedReplacementConfirmation {
			return ErrAdoptedReplacementConfirmationRequired
		}
		for _, adopted := range adoptedFiles {
			if adopted.authorized {
				continue
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO adopted_replacement_authorizations(workflow_id,adopted_file_id,destination_relative,source_size,source_modtime_ns,authorized_by,authorized_at) VALUES($1,$2,$3,$4,$5,'owner',$6)`, workflowID.String(), adopted.id, adopted.destinationRelative, adopted.size, adopted.modtimeNS, now.UTC()); err != nil {
				return err
			}
		}
		detail, _ := json.Marshal(map[string]any{"adopted_files": len(adoptedFiles), "variant": variant, "search_queued": true})
		if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','workflow.adopted_replacement_authorized','workflow',$2,$3,$4)`, uuid.NewV7().String(), workflowID.String(), detail, now.UTC()); err != nil {
			return err
		}
	}
	if outputFailure != nil {
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_release_exclusions(workflow_id,candidate_id,indexer_instance_id,native_key,verification_id,failure_kind,reason,created_at)
			VALUES($1,$2,$3,$4,NULL,'output_verification',$5,$6)
			ON CONFLICT(workflow_id,indexer_instance_id,native_key) DO NOTHING`, workflowID.String(), outputFailure.candidateID.String(), outputFailure.indexerID.String(), outputFailure.nativeKey, outputFailure.reason, now.UTC()); err != nil {
			return err
		}
	}
	newRevision := revision + 1
	if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='searching',revision=$2,updated_at=$3,attention_code=NULL,attention_detail=NULL WHERE id=$1`, workflowID.String(), newRevision, now.UTC()); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,'searching','owner requested search','owner',$4)`, workflowID.String(), newRevision, state, now.UTC()); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"workflow_id": workflowID.String()})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'workflow.search_requested',$4,$5,$5)`, uuid.NewV7().String(), workflowID.String(), newRevision, string(payload), now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
