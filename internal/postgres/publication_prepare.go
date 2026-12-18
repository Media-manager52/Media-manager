package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/workflows"
)

func (store *Store) PreparePublication(ctx context.Context, workflowID, jobID uuid.UUID, plans []PublicationPlan, now time.Time) ([]PublicationVersion, error) {
	if len(plans) == 0 {
		return nil, errors.New("publication plan is empty")
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	var state workflows.State
	var revision int64
	var rootID string
	var attemptText *string
	if err := transaction.QueryRow(ctx, `SELECT state,revision,root_id::text,grab_attempt_id::text FROM workflows WHERE id=$1 FOR UPDATE`, workflowID.String()).Scan(&state, &revision, &rootID, &attemptText); err != nil {
		return nil, err
	}
	if attemptText == nil || *attemptText != jobID.String() {
		return nil, ErrConcurrentModification
	}
	if state == workflows.StateImportComplete {
		if _, err := transaction.Exec(ctx, `UPDATE workflows SET state='verifying',revision=revision+1,updated_at=$2 WHERE id=$1`, workflowID.String(), now.UTC()); err != nil {
			return nil, err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,'import_complete','verifying','building a contained library publication plan','worker',$3)`, workflowID.String(), revision+1, now.UTC()); err != nil {
			return nil, err
		}
		revision++
		state = workflows.StateVerifying
	}
	if state != workflows.StateVerifying && state != workflows.StatePublishing {
		return nil, ErrConcurrentModification
	}
	versions := make([]PublicationVersion, 0, len(plans))
	for _, plan := range plans {
		linkID := uuid.NewV7()
		var linkText string
		if err := transaction.QueryRow(ctx, `INSERT INTO library_links(id,root_id,destination_relative,created_at) VALUES($1,$2,$3,$4)
			ON CONFLICT(root_id,destination_relative) DO UPDATE SET destination_relative=EXCLUDED.destination_relative RETURNING id::text`, linkID.String(), rootID, plan.DestinationRelative, now.UTC()).Scan(&linkText); err != nil {
			return nil, err
		}
		linkID, _ = uuid.Parse(linkText)
		var existing PublicationVersion
		var existingText, existingSource, existingTarget, existingDestination string
		err := transaction.QueryRow(ctx, `SELECT version.id::text,version.state,version.generation,version.source_relative,version.plex_visible_target,link.destination_relative
			FROM library_link_versions version JOIN library_links link ON link.id=version.library_link_id
			WHERE version.workflow_id=$1 AND version.altmount_job_id=$2 AND version.source_asset_id=$3`, workflowID.String(), jobID.String(), plan.AssetID.String()).Scan(&existingText, &existing.State, &existing.Generation, &existingSource, &existingTarget, &existingDestination)
		if err == nil {
			if existingSource != plan.SourceRelative || existingTarget != plan.PlexVisibleTarget || existingDestination != plan.DestinationRelative {
				return nil, errors.New("persisted publication plan differs from the retry plan")
			}
			existing.ID, _ = uuid.Parse(existingText)
			existing.AssetID = plan.AssetID
			existing.DestinationRelative = plan.DestinationRelative
			existing.SourceRelative = plan.SourceRelative
			existing.PlexVisibleTarget = plan.PlexVisibleTarget
			if err := preparePublicationCompanions(ctx, transaction, existing.ID, plan.Companions); err != nil {
				return nil, err
			}
			versions = append(versions, existing)
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		var generation int
		if err := transaction.QueryRow(ctx, `SELECT COALESCE(MAX(generation),0)+1 FROM library_link_versions WHERE library_link_id=$1`, linkID.String()).Scan(&generation); err != nil {
			return nil, err
		}
		versionID := uuid.NewV7()
		if _, err := transaction.Exec(ctx, `INSERT INTO library_link_versions(id,library_link_id,workflow_id,source_asset_id,altmount_job_id,generation,source_relative,plex_visible_target,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'planned')`, versionID.String(), linkID.String(), workflowID.String(), plan.AssetID.String(), jobID.String(), generation, plan.SourceRelative, plan.PlexVisibleTarget); err != nil {
			return nil, err
		}
		if err := preparePublicationCompanions(ctx, transaction, versionID, plan.Companions); err != nil {
			return nil, err
		}
		versions = append(versions, PublicationVersion{ID: versionID, AssetID: plan.AssetID, DestinationRelative: plan.DestinationRelative, SourceRelative: plan.SourceRelative, PlexVisibleTarget: plan.PlexVisibleTarget, State: "planned", Generation: generation})
	}
	if err := transaction.Commit(ctx); err != nil {
		return nil, err
	}
	return versions, nil
}

func preparePublicationCompanions(ctx context.Context, transaction pgx.Tx, versionID uuid.UUID, plans []PublicationCompanionPlan) error {
	for _, plan := range plans {
		var existingSource, existingDestination, existingTarget, existingLanguage string
		var existingForced, existingHearing *bool
		err := transaction.QueryRow(ctx, `SELECT source_relative,destination_relative,plex_visible_target,language,forced,hearing_impaired FROM library_link_companions WHERE link_version_id=$1 AND source_asset_id=$2`, versionID.String(), plan.AssetID.String()).Scan(&existingSource, &existingDestination, &existingTarget, &existingLanguage, &existingForced, &existingHearing)
		if err == nil {
			if existingSource != plan.SourceRelative || existingDestination != plan.DestinationRelative || existingTarget != plan.PlexVisibleTarget || existingLanguage != plan.Language || !sameOptionalBool(existingForced, plan.Forced) || !sameOptionalBool(existingHearing, plan.HearingImpaired) {
				return errors.New("persisted subtitle companion plan differs from the retry plan")
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err := transaction.Exec(ctx, `INSERT INTO library_link_companions(id,link_version_id,source_asset_id,language,forced,hearing_impaired,source_relative,destination_relative,plex_visible_target,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'planned')`, uuid.NewV7().String(), versionID.String(), plan.AssetID.String(), plan.Language, plan.Forced, plan.HearingImpaired, plan.SourceRelative, plan.DestinationRelative, plan.PlexVisibleTarget); err != nil {
			return err
		}
	}
	var count int
	if err := transaction.QueryRow(ctx, `SELECT count(*) FROM library_link_companions WHERE link_version_id=$1`, versionID.String()).Scan(&count); err != nil {
		return err
	}
	if count != len(plans) {
		return errors.New("persisted subtitle companion set differs from the retry plan")
	}
	return nil
}

func sameOptionalBool(left, right *bool) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
