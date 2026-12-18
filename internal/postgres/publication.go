package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

type PublicationAsset struct {
	ID           uuid.UUID
	RelativePath string
	Size         int64
	Episodes     []packs.ExpectedEpisode
	Companions   []PublicationCompanion
}

type PublicationCompanion struct {
	AssetID         uuid.UUID
	RelativePath    string
	Language        string
	Forced          *bool
	HearingImpaired *bool
}

type PublicationContext struct {
	Workflow              workflows.Workflow
	Media                 catalog.MediaItem
	Root                  LibraryRoot
	AltMount              Integration
	InventoryRootRelative string
	Assets                []PublicationAsset
	Technical             []string
	ReleaseToken          string
}

type PublicationVersion struct {
	ID                  uuid.UUID
	AssetID             uuid.UUID
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
	State               string
	Generation          int
}

type PublicationPlan struct {
	AssetID             uuid.UUID
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
	Companions          []PublicationCompanionPlan
}

type PublicationCompanionPlan struct {
	AssetID             uuid.UUID
	Language            string
	Forced              *bool
	HearingImpaired     *bool
	DestinationRelative string
	SourceRelative      string
	PlexVisibleTarget   string
}

func (store *Store) LoadPublicationContext(ctx context.Context, workflowID, jobID uuid.UUID) (PublicationContext, error) {
	workflow, err := store.GetWorkflow(ctx, workflowID)
	if err != nil {
		return PublicationContext{}, err
	}
	if workflow.State == workflows.StatePlexScanning || workflow.State == workflows.StatePlexConfirmed {
		return PublicationContext{Workflow: workflow}, nil
	}
	if workflow.State != workflows.StateImportComplete && workflow.State != workflows.StateVerifying && workflow.State != workflows.StatePublishing {
		return PublicationContext{}, ErrConcurrentModification
	}
	if workflow.GrabAttemptID == nil || *workflow.GrabAttemptID != jobID {
		return PublicationContext{}, ErrConcurrentModification
	}
	if workflow.SelectedRelease == nil {
		return PublicationContext{}, errors.New("publication has no selected release identity")
	}
	var currentJob bool
	if err := store.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM altmount_jobs job
		JOIN workflows workflow ON workflow.id=job.workflow_id
		WHERE job.id=$1 AND job.workflow_id=$2 AND job.candidate_id=workflow.selected_release_id AND job.state='import_complete'
	)`, jobID.String(), workflowID.String()).Scan(&currentJob); err != nil {
		return PublicationContext{}, err
	}
	if !currentJob {
		return PublicationContext{}, ErrConcurrentModification
	}
	var result PublicationContext
	result.Workflow = workflow
	var mediaID string
	var year *int16
	var revision int64
	err = store.Pool.QueryRow(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE id=$1`, workflow.MediaID.String()).Scan(&mediaID, &result.Media.Kind, &result.Media.Title, &year, &revision, &result.Media.CreatedAt, &result.Media.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicationContext{}, ErrNotFound
	}
	if err != nil {
		return PublicationContext{}, err
	}
	result.Media.ID, _ = uuid.Parse(mediaID)
	result.Media.Revision = uint64(revision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.Media.Identities, err = store.Identities(ctx, result.Media.ID)
	if err != nil {
		return PublicationContext{}, err
	}
	result.ReleaseToken = releaseToken(*workflow.SelectedRelease)
	var factsBody []byte
	if factErr := store.Pool.QueryRow(ctx, `SELECT observation.normalized_facts FROM release_candidates candidate JOIN release_observations observation ON observation.id=candidate.observation_id WHERE candidate.id=$1`, workflow.SelectedRelease.String()).Scan(&factsBody); factErr == nil {
		var facts []releases.Fact
		if json.Unmarshal(factsBody, &facts) == nil {
			for _, fact := range facts {
				if fact.State == releases.FactConflicting || fact.State == releases.FactUnknown {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(fact.Name)) {
				case "resolution", "source", "video_codec", "dynamic_range", "audio_codec":
					result.Technical = append(result.Technical, fact.Values...)
				}
			}
		}
	}
	roots, err := store.ListLibraryRoots(ctx)
	if err != nil {
		return PublicationContext{}, err
	}
	for _, root := range roots {
		if root.ID == workflow.RootID && root.Enabled {
			result.Root = root
			break
		}
	}
	if result.Root.ID == (uuid.UUID{}) || result.Root.PlexInstanceID == nil || result.Root.PlexLibraryID == "" {
		return PublicationContext{}, errors.New("library root has no enabled Plex mapping")
	}
	result.AltMount, err = store.Integration(ctx, workflow.DownloadClientID)
	if err != nil {
		return PublicationContext{}, err
	}
	if result.AltMount.Kind != "altmount" || !result.AltMount.Enabled {
		return PublicationContext{}, errors.New("workflow does not use an enabled AltMount client")
	}
	var inventoryID string
	err = store.Pool.QueryRow(ctx, `SELECT inventory.id::text,inventory.root_relative
		FROM altmount_output_inventories inventory
		WHERE inventory.job_id=$1
		ORDER BY inventory.generation DESC,inventory.frozen_at DESC,inventory.id DESC LIMIT 1`, jobID.String()).Scan(&inventoryID, &result.InventoryRootRelative)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicationContext{}, ErrNotFound
	}
	if err != nil {
		return PublicationContext{}, err
	}
	var verificationID string
	var verificationStatus string
	if err := store.Pool.QueryRow(ctx, `SELECT id::text,status FROM subtitle_verifications WHERE altmount_job_id=$1 AND inventory_id=$2`, jobID.String(), inventoryID).Scan(&verificationID, &verificationStatus); err != nil {
		return PublicationContext{}, err
	}
	if verificationStatus != "verified" {
		return PublicationContext{}, errors.New("AltMount output subtitle requirements are not verified")
	}
	if result.Media.Kind == catalog.KindMovie {
		// Publish the file actually inspected, not a new largest-file guess over
		// the inventory (which may also contain sizeable, unverified extras).
		rows, queryErr := store.Pool.Query(ctx, `SELECT asset.id::text,asset.relative_path,asset.size_bytes FROM altmount_output_assets asset
			WHERE asset.inventory_id=$1 AND EXISTS(
			 SELECT 1 FROM subtitle_verifications verification,jsonb_array_elements(verification.evidence->'videos') video
			 WHERE verification.id=$2 AND verification.status='verified' AND verification.inventory_id=asset.inventory_id
			 AND video->>'asset_id'=asset.id::text AND video->>'relative_path'=asset.relative_path)
			ORDER BY asset.size_bytes DESC,asset.relative_path`, inventoryID, verificationID)
		if queryErr != nil {
			return PublicationContext{}, queryErr
		}
		defer rows.Close()
		for rows.Next() {
			var asset PublicationAsset
			var idText string
			if err := rows.Scan(&idText, &asset.RelativePath, &asset.Size); err != nil {
				return PublicationContext{}, err
			}
			asset.ID, _ = uuid.Parse(idText)
			if packs.PlayableFile(asset.RelativePath) && !packs.IsSample(asset.RelativePath) {
				result.Assets = append(result.Assets, asset)
			}
		}
		if err := rows.Err(); err != nil {
			return PublicationContext{}, err
		}
		if len(result.Assets) != 1 {
			return PublicationContext{}, errors.New("movie verification does not identify exactly one playable media asset")
		}
		result.Assets = result.Assets[:1]
		if err := store.loadPublicationCompanions(ctx, verificationID, &result); err != nil {
			return PublicationContext{}, err
		}
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT group_row.id,asset.id::text,asset.relative_path,asset.size_bytes,episode.season,episode.episode,COALESCE(expected.provider_episode_id,''),COALESCE(expected.title,'')
		FROM pack_evaluations evaluation
		JOIN pack_content_groups group_row ON group_row.evaluation_id=evaluation.id
		JOIN pack_group_assets group_asset ON group_asset.group_id=group_row.id
		JOIN altmount_output_assets asset ON asset.id=group_asset.asset_id
		JOIN pack_group_episodes episode ON episode.group_id=group_row.id
		LEFT JOIN pack_expected_episodes expected ON expected.expectation_id=evaluation.expectation_id AND expected.season=episode.season AND expected.episode=episode.episode
		WHERE evaluation.inventory_id=$1 AND evaluation.verdict='verified'
		ORDER BY group_row.ordinal,asset.relative_path,episode.season,episode.episode`, inventoryID)
	if err != nil {
		return PublicationContext{}, err
	}
	defer rows.Close()
	groupIndex := make(map[string]int)
	for rows.Next() {
		var groupID, assetID, relativePath, providerEpisodeID, title string
		var size int64
		var season, episode int16
		if err := rows.Scan(&groupID, &assetID, &relativePath, &size, &season, &episode, &providerEpisodeID, &title); err != nil {
			return PublicationContext{}, err
		}
		key := groupID + "\x00" + assetID
		index, exists := groupIndex[key]
		if !exists {
			parsed, parseErr := uuid.Parse(assetID)
			if parseErr != nil {
				return PublicationContext{}, parseErr
			}
			index = len(result.Assets)
			groupIndex[key] = index
			result.Assets = append(result.Assets, PublicationAsset{ID: parsed, RelativePath: relativePath, Size: size})
		}
		result.Assets[index].Episodes = append(result.Assets[index].Episodes, packs.ExpectedEpisode{Key: packs.EpisodeKey{Season: uint16(season), Episode: uint16(episode)}, ProviderEpisodeID: providerEpisodeID, Title: title})
	}
	if err := rows.Err(); err != nil {
		return PublicationContext{}, err
	}
	if len(result.Assets) == 0 {
		return PublicationContext{}, errors.New("verified season pack has no content groups")
	}
	if err := store.loadPublicationCompanions(ctx, verificationID, &result); err != nil {
		return PublicationContext{}, err
	}
	return result, nil
}

func (store *Store) loadPublicationCompanions(ctx context.Context, verificationID string, result *PublicationContext) error {
	byVideo := make(map[uuid.UUID]int, len(result.Assets))
	for index, asset := range result.Assets {
		byVideo[asset.ID] = index
	}
	rows, err := store.Pool.Query(ctx, `SELECT companion.video_asset_id::text,companion.subtitle_asset_id::text,companion.relative_path,companion.language,companion.forced,companion.hearing_impaired FROM subtitle_verification_companions companion WHERE companion.verification_id=$1 ORDER BY companion.relative_path`, verificationID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var videoText, assetText string
		var item PublicationCompanion
		if err := rows.Scan(&videoText, &assetText, &item.RelativePath, &item.Language, &item.Forced, &item.HearingImpaired); err != nil {
			return err
		}
		videoID, _ := uuid.Parse(videoText)
		index, exists := byVideo[videoID]
		if !exists {
			return errors.New("verified subtitle companion has no selected video")
		}
		item.AssetID, _ = uuid.Parse(assetText)
		result.Assets[index].Companions = append(result.Assets[index].Companions, item)
	}
	return rows.Err()
}
