package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/workflows"
)

// PlexConfirmation records one verified Plex item path and identity for a scan.
type PlexConfirmation struct {
	RatingKey    string
	Path         string
	ProviderGUID string
	ConfirmedAt  time.Time
}

type PlexVersion struct {
	VersionID           uuid.UUID
	DestinationRelative string
	PlexVisiblePath     string
	Episodes            []packs.EpisodeKey
}

type PlexScanContext struct {
	ID           uuid.UUID
	State        string
	Revision     uint64
	PollAttempts int
	RequestedAt  time.Time
	DeadlineAt   time.Time
	Workflow     workflows.Workflow
	Media        catalog.MediaItem
	Root         LibraryRoot
	Integration  Integration
	Versions     []PlexVersion
}

func (store *Store) LoadPlexScan(ctx context.Context, scanID uuid.UUID) (PlexScanContext, error) {
	var result PlexScanContext
	var scanIDText, workflowID, mediaID, rootID, profileID, clientID, integrationID string
	var workflowRevision, scanRevision, mediaRevision int64
	var year *int16
	var config []byte
	err := store.Pool.QueryRow(ctx, `SELECT scan.id::text,scan.state,scan.revision,scan.poll_attempts,scan.requested_at,scan.deadline_at,
		workflow.id::text,workflow.state,workflow.revision,workflow.media_id::text,workflow.root_id::text,workflow.quality_profile_id::text,workflow.download_client_id::text,
		media.kind,media.title,media.year,media.revision,media.created_at,media.updated_at,
		root.name,root.destination_root,root.plex_visible_root,root.source_visible_root,root.plex_library_id,root.is_default,root.enabled,
		integration.id::text,integration.kind,integration.name,integration.enabled,integration.is_default,integration.config,COALESCE(integration.secret_ref,''),integration.created_at,integration.updated_at
		FROM plex_scan_requests scan
		JOIN workflows workflow ON workflow.id=scan.workflow_id
		JOIN media_items media ON media.id=workflow.media_id
		JOIN library_roots root ON root.id=workflow.root_id
		JOIN integration_instances integration ON integration.id=scan.plex_instance_id
		WHERE scan.id=$1`, scanID.String()).Scan(&scanIDText, &result.State, &scanRevision, &result.PollAttempts, &result.RequestedAt, &result.DeadlineAt,
		&workflowID, &result.Workflow.State, &workflowRevision, &mediaID, &rootID, &profileID, &clientID,
		&result.Media.Kind, &result.Media.Title, &year, &mediaRevision, &result.Media.CreatedAt, &result.Media.UpdatedAt,
		&result.Root.Name, &result.Root.DestinationRoot, &result.Root.PlexVisibleRoot, &result.Root.SourceVisibleRoot, &result.Root.PlexLibraryID, &result.Root.Default, &result.Root.Enabled,
		&integrationID, &result.Integration.Kind, &result.Integration.Name, &result.Integration.Enabled, &result.Integration.Default, &config, &result.Integration.SecretRef, &result.Integration.CreatedAt, &result.Integration.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlexScanContext{}, ErrNotFound
	}
	if err != nil {
		return PlexScanContext{}, err
	}
	result.ID = scanID
	result.Revision = uint64(scanRevision)
	result.Workflow.ID, _ = uuid.Parse(workflowID)
	result.Workflow.MediaID, _ = uuid.Parse(mediaID)
	result.Workflow.RootID, _ = uuid.Parse(rootID)
	result.Workflow.QualityProfileID, _ = uuid.Parse(profileID)
	result.Workflow.DownloadClientID, _ = uuid.Parse(clientID)
	result.Workflow.Revision = uint64(workflowRevision)
	result.Media.ID = result.Workflow.MediaID
	result.Media.Revision = uint64(mediaRevision)
	if year != nil {
		converted := uint16(*year)
		result.Media.Year = &converted
	}
	result.Media.Identities, err = store.Identities(ctx, result.Media.ID)
	if err != nil {
		return PlexScanContext{}, err
	}
	result.Root.ID = result.Workflow.RootID
	parsedIntegration, _ := uuid.Parse(integrationID)
	result.Integration.ID = parsedIntegration
	result.Integration.Config = append(json.RawMessage(nil), config...)
	rows, err := store.Pool.Query(ctx, `SELECT version.id::text,link.destination_relative,episode.season,episode.episode
		FROM library_link_versions version
		JOIN library_links link ON link.id=version.library_link_id
		JOIN plex_scan_requests scan ON scan.id=$2
		LEFT JOIN LATERAL (
			SELECT DISTINCT group_episode.season,group_episode.episode
			FROM pack_group_assets group_asset
			JOIN pack_content_groups content_group ON content_group.id=group_asset.group_id
			JOIN pack_evaluations evaluation ON evaluation.id=content_group.evaluation_id AND evaluation.verdict='verified'
			JOIN pack_group_episodes group_episode ON group_episode.group_id=content_group.id
			WHERE group_asset.asset_id=version.source_asset_id
		) episode ON true
		WHERE version.workflow_id=$1 AND version.altmount_job_id=scan.altmount_job_id
		ORDER BY link.destination_relative,episode.season,episode.episode`, result.Workflow.ID.String(), scanID.String())
	if err != nil {
		return PlexScanContext{}, err
	}
	defer rows.Close()
	versionIndex := make(map[string]int)
	for rows.Next() {
		var version PlexVersion
		var versionID string
		var season, episode *int16
		if err := rows.Scan(&versionID, &version.DestinationRelative, &season, &episode); err != nil {
			return PlexScanContext{}, err
		}
		index, exists := versionIndex[versionID]
		if !exists {
			version.VersionID, _ = uuid.Parse(versionID)
			version.PlexVisiblePath = filepath.Join(result.Root.PlexVisibleRoot, version.DestinationRelative)
			index = len(result.Versions)
			versionIndex[versionID] = index
			result.Versions = append(result.Versions, version)
		}
		if season != nil && episode != nil {
			result.Versions[index].Episodes = append(result.Versions[index].Episodes, packs.EpisodeKey{Season: uint16(*season), Episode: uint16(*episode)})
		}
	}
	if err := rows.Err(); err != nil {
		return PlexScanContext{}, err
	}
	if len(result.Versions) == 0 {
		return PlexScanContext{}, errors.New("Plex scan has no library versions")
	}
	if result.Media.Kind == catalog.KindSeries {
		for _, version := range result.Versions {
			if len(version.Episodes) == 0 {
				return PlexScanContext{}, errors.New("series publication has no exact episode expectations")
			}
		}
	}
	return result, nil
}
