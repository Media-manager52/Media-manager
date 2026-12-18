package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/workflows"
)

// PlanAudioUpgrade opens an upgrade for a published Media Manager file that
// lacks the audio language its library requires, exactly like a repair of a
// broken file: the old file plays until Plex confirms the replacement. A
// title originally in the required language needs none, and a file whose
// last upgrade found nothing is not retried before its retry time.
func (store *Store) PlanAudioUpgrade(ctx context.Context, altMountID uuid.UUID, filePath string, upgrade AudioUpgrade, now time.Time) (string, error) {
	return store.planManagedRepair(ctx, altMountID, 0, filePath, &upgrade, RepairReasonMissingAudio, now)
}

func (store *Store) planManagedRepair(ctx context.Context, altMountID uuid.UUID, healthID int64, filePath string, upgrade *AudioUpgrade, reason string, now time.Time) (string, error) {
	return store.planManagedRepairForFile(ctx, altMountID, healthID, filePath, upgrade, reason, now, nil)
}

func (store *Store) planManagedRepairForFile(ctx context.Context, altMountID uuid.UUID, healthID int64, filePath string, upgrade *AudioUpgrade, reason string, now time.Time, versionID *uuid.UUID) (string, error) {
	filePath = strings.Trim(strings.TrimSpace(filePath), "/")
	if filePath == "" {
		return "", errors.New("AltMount health item has no file path")
	}
	tx, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var versionValue any
	if versionID != nil {
		versionValue = versionID.String()
	}
	var linkVersionID, workflowID, mediaID, variant, rootID, profileID, assetID, releaseTitle, kind, originalLanguage, edition string
	var clientID *string
	var terminal bool
	err = tx.QueryRow(ctx, `SELECT version.id::text,workflow.id::text,workflow.media_id::text,workflow.variant,workflow.root_id::text,workflow.quality_profile_id::text,
			workflow.download_client_id::text,asset.id::text,COALESCE(candidate.title,''),media.kind,workflow.terminal_at IS NOT NULL,
			COALESCE((SELECT data->>'original_language' FROM media_metadata WHERE media_id=media.id),''),workflow.edition
		FROM altmount_output_inventories inventory
		JOIN altmount_jobs inventory_job ON inventory_job.id=inventory.job_id AND inventory_job.altmount_instance_id=$2
		JOIN altmount_output_assets asset ON asset.inventory_id=inventory.id AND inventory.root_relative || '/' || asset.relative_path=$1
		JOIN library_link_versions version ON version.source_asset_id=asset.id AND version.state='current'
		JOIN workflows workflow ON workflow.id=version.workflow_id
		JOIN media_items media ON media.id=workflow.media_id AND media.deleted_at IS NULL
		LEFT JOIN altmount_jobs job ON job.id=version.altmount_job_id
		LEFT JOIN release_candidates candidate ON candidate.id=job.candidate_id
		WHERE $1 LIKE inventory.root_relative || '/%' AND ($3::uuid IS NULL OR version.id=$3::uuid)
		ORDER BY version.id LIMIT 1`, filePath, altMountID.String(), versionValue).Scan(&linkVersionID, &workflowID, &mediaID, &variant, &rootID, &profileID, &clientID, &assetID, &releaseTitle, &kind, &terminal, &originalLanguage, &edition)
	if errors.Is(err, pgx.ErrNoRows) {
		if versionID == nil && (reason == RepairReasonCorrupted || reason == RepairReasonMissingFile) {
			// No confirmed publication: the file may belong to one still
			// waiting on the owner after its Plex confirmation timed out.
			_ = tx.Rollback(ctx)
			return store.rejectUnconfirmedBrokenFile(ctx, altMountID, filePath, reason, now)
		}
		return RepairUnmanaged, nil
	}
	if err != nil {
		return "", err
	}
	if !terminal {
		// The workflow that published the file is still acquiring or publishing.
		return RepairBusy, nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_repairs WHERE broken_link_version_id=$1 AND state IN ('open','needs_attention'))`, linkVersionID).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return RepairAlreadyOpen, nil
	}
	openDetail, actor := "AltMount reports missing Usenet articles; a replacement is being acquired", "worker"
	switch reason {
	case RepairReasonMissingFile:
		openDetail = "AltMount no longer has the published file (its Usenet articles went missing); a replacement is being acquired"
	case RepairReasonOwner:
		openDetail, actor = "the owner asked for this file to be replaced; it keeps playing until the replacement is confirmed", "owner"
	}
	if upgrade != nil {
		reason, openDetail = RepairReasonMissingAudio, "the file has no "+upgrade.Language+" audio track; a dubbed replacement is being acquired"
		if language, _ := languages.Canonical(originalLanguage); language == upgrade.Language {
			return RepairNotNeeded, nil
		}
		var recent bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM altmount_repairs WHERE broken_link_version_id=$1 AND reason=$2 AND state='not_found' AND retry_after>$3)`, linkVersionID, reason, now.UTC()).Scan(&recent); err != nil {
			return "", err
		}
		if recent {
			return RepairRecentlyTried, nil
		}
	}
	repairID := uuid.NewV7()
	createdWorkflow := false
	insertRepair := func(state, scopeVariant, detail string, repairWorkflow *string) error {
		_, err := tx.Exec(ctx, `INSERT INTO altmount_repairs(id,altmount_instance_id,altmount_health_id,altmount_file_path,broken_link_version_id,media_id,variant,repair_workflow_id,broken_release_title,state,detail,created_at,reason,created_workflow)
			VALUES($1,$2,NULLIF($3,0),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, repairID.String(), altMountID.String(), healthID, filePath, linkVersionID, mediaID, scopeVariant, repairWorkflow, releaseTitle, state, detail, now.UTC(), reason, createdWorkflow)
		return err
	}
	scopeVariant, detail := repairScope(ctx, tx, kind, variant, assetID)
	if scopeVariant == "" {
		if err := insertRepair("needs_attention", variant, detail, nil); err != nil {
			return "", err
		}
		return RepairNeedsAttention, tx.Commit(ctx)
	}
	var activeWorkflow, activeRoot, activeProfile string
	err = tx.QueryRow(ctx, `SELECT id::text,root_id::text,quality_profile_id::text FROM workflows WHERE media_id=$1 AND variant=$2 AND edition=$3 AND terminal_at IS NULL`, mediaID, scopeVariant, edition).Scan(&activeWorkflow, &activeRoot, &activeProfile)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	wantProfile := ""
	if upgrade != nil {
		wantProfile = upgrade.ProfileID.String()
	}
	if activeWorkflow != "" && !repairMayAttach(activeRoot, activeProfile, rootID, wantProfile) {
		return RepairBusy, nil
	}
	outcome := RepairAttached
	if activeWorkflow == "" {
		outcome = RepairOpened
		scope, _ := workflows.ParseVariant(scopeVariant)
		var seriesIdentity string
		var sourceRevision int64
		if scope.Kind == workflows.VariantEpisode {
			err := tx.QueryRow(ctx, `SELECT expectation.series_identity,expectation.source_revision FROM pack_expectation_sets expectation
				WHERE expectation.workflow_id=$1 AND EXISTS(SELECT 1 FROM pack_expected_episodes episode WHERE episode.expectation_id=expectation.id AND episode.season=$2 AND episode.episode=$3)
				ORDER BY expectation.frozen_at DESC LIMIT 1`, workflowID, int16(scope.Season), int16(scope.Episode)).Scan(&seriesIdentity, &sourceRevision)
			if errors.Is(err, pgx.ErrNoRows) {
				if err := insertRepair("needs_attention", scopeVariant, fmt.Sprintf("season %d episode %d has no frozen episode expectation to repair from", scope.Season, scope.Episode), nil); err != nil {
					return "", err
				}
				return RepairNeedsAttention, tx.Commit(ctx)
			}
			if err != nil {
				return "", err
			}
		}
		media, parseMedia := uuid.Parse(mediaID)
		root, parseRoot := uuid.Parse(rootID)
		profile, parseProfile := uuid.Parse(profileID)
		if parseMedia != nil || parseRoot != nil || parseProfile != nil {
			return "", errors.New("repair source workflow has invalid identifiers")
		}
		if upgrade != nil {
			profile = upgrade.ProfileID
		}
		// Acquire through the source workflow's download client, or the
		// AltMount client that reported the broken file.
		client := altMountID
		if clientID != nil {
			if parsed, parseErr := uuid.Parse(*clientID); parseErr == nil {
				client = parsed
			}
		}
		workflow := workflows.NewWithClient(media, root, profile, client, now.UTC())
		if err := store.insertManualWorkflow(ctx, tx, workflow, scopeVariant, true); err != nil {
			return "", err
		}
		if scope.Kind == workflows.VariantEpisode {
			if err := insertEpisodeExpectation(ctx, tx, workflow.ID, media, seriesIdentity, sourceRevision, scope.Season, scope.Episode, now); err != nil {
				return "", err
			}
		}
		activeWorkflow = workflow.ID.String()
		createdWorkflow = true
	}
	if err := insertRepair("open", scopeVariant, openDetail, &activeWorkflow); err != nil {
		return "", err
	}
	auditDetail, _ := json.Marshal(map[string]any{"repair_id": repairID.String(), "file": filePath, "variant": scopeVariant, "workflow_id": activeWorkflow, "broken_release": releaseTitle, "outcome": outcome, "reason": reason})
	if _, err := tx.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'library.repair_opened','media',$3,$4,$5)`, uuid.NewV7().String(), actor, mediaID, string(auditDetail), now.UTC()); err != nil {
		return "", err
	}
	return outcome, tx.Commit(ctx)
}

// repairMayAttach reports whether a repair may ride on a workflow that is
// already acquiring the same title. That workflow publishes into its own
// library with its own quality profile, and its confirmation retires the
// broken file, so it must be for the broken file's library and, for an audio
// upgrade, use the profile that requires the missing audio. Otherwise the
// repair waits (RepairBusy) until that workflow ends.
func repairMayAttach(activeRoot, activeProfile, wantRoot, wantProfile string) bool {
	if activeRoot != wantRoot {
		return false
	}
	return wantProfile == "" || activeProfile == wantProfile
}

// repairScope returns the variant a replacement is acquired for, or "" and a
// reason when the broken file cannot be mapped to one movie or one episode.
func repairScope(ctx context.Context, tx pgx.Tx, kind, variant, assetID string) (string, string) {
	scope, ok := workflows.ParseVariant(variant)
	if !ok {
		return "", "the published workflow scope is not recognized"
	}
	switch {
	case catalog.MediaKind(kind) == catalog.KindMovie && scope.Kind == workflows.VariantDefault:
		return "default", ""
	case scope.Kind == workflows.VariantEpisode:
		return variant, ""
	case scope.Kind == workflows.VariantSeason:
		rows, err := tx.Query(ctx, `SELECT DISTINCT episode.season,episode.episode FROM pack_group_assets asset
			JOIN pack_group_episodes episode ON episode.group_id=asset.group_id WHERE asset.asset_id=$1 ORDER BY 1,2`, assetID)
		if err != nil {
			return "", "the season-pack file could not be mapped to an episode"
		}
		defer rows.Close()
		var episodes [][2]int16
		for rows.Next() {
			var season, episode int16
			if rows.Scan(&season, &episode) == nil {
				episodes = append(episodes, [2]int16{season, episode})
			}
		}
		if len(episodes) != 1 || episodes[0][0] < 0 || episodes[0][1] <= 0 {
			return "", fmt.Sprintf("the season-pack file covers %d episodes; repair it by searching the season", len(episodes))
		}
		return workflows.EpisodeVariant(uint16(episodes[0][0]), uint16(episodes[0][1])), ""
	}
	return "", "the published workflow scope is not repairable"
}
