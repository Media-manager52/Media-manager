package postgres

import (
	"context"
	"encoding/json"
	"path/filepath"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

type ManagedFile struct {
	ID                   uuid.UUID         `json:"id"`
	MediaID              uuid.UUID         `json:"media_id"`
	MediaKind            catalog.MediaKind `json:"media_kind"`
	Title                string            `json:"title"`
	Year                 *uint16           `json:"year,omitempty"`
	RootName             string            `json:"root_name"`
	RootID               uuid.UUID         `json:"root_id"`
	Edition              string            `json:"edition"`
	DestinationRelative  string            `json:"destination_relative"`
	SourceRelative       string            `json:"source_relative"`
	PlexVisibleTarget    string            `json:"plex_visible_target"`
	State                string            `json:"state"`
	Generation           int               `json:"generation"`
	PlexConfirmed        bool              `json:"plex_confirmed"`
	VerifiedAt           *time.Time        `json:"verified_at,omitempty"`
	DisplacedAt          *time.Time        `json:"displaced_at,omitempty"`
	RemovedAt            *time.Time        `json:"removed_at,omitempty"`
	Variant              string            `json:"variant"`
	Origin               string            `json:"origin"`
	QualityProfile       string            `json:"quality_profile"`
	QualityEvidenceState string            `json:"quality_evidence_state"`
	QualityEvidence      json.RawMessage   `json:"quality_evidence"`
	SourceSizeBytes      *int64            `json:"source_size_bytes,omitempty"`
	SourceModifiedAt     *time.Time        `json:"source_modified_at,omitempty"`
	OriginalSourceRoot   string            `json:"original_source_root,omitempty"`
	AdoptionBatchID      *uuid.UUID        `json:"adoption_batch_id,omitempty"`
	PlexProviderGUID     string            `json:"plex_provider_guid,omitempty"`
	// PlexTargetInsideLibrary reports whether the stored symlink target already
	// lies inside the Plex-visible library root. When it does not, the managed
	// library directory is the only truthful path that is contained by the
	// library, so the read model reports that directory instead of a target
	// that escapes the root.
	PlexTargetInsideLibrary bool `json:"-"`
}

func (store *Store) ListManagedFiles(ctx context.Context, limit int) ([]ManagedFile, error) {
	return store.managedFiles(ctx, nil, nil, limit)
}

// ListManagedFilesPage lets the owner page through every managed file. The
// read model is a UNION of published link generations and adopted files, so
// the offset is applied after the deterministic state/verified-at ordering.
func (store *Store) ListManagedFilesPage(ctx context.Context, limit, offset int) ([]ManagedFile, error) {
	return store.managedFilesPage(ctx, nil, nil, limit, offset)
}

// managedPublicationPath is the files-API presentation rule. A managed symlink
// whose stored target escapes the Plex-visible library cannot be reported as a
// contained publication path, so the real managed library directory (which is
// inside the library) is reported instead. Adoption rows always carry the
// real library file path and are returned unchanged. The stored symlink
// target and every removal check keep using the durable column.
func managedPublicationPath(origin, plexVisibleTarget string, targetInsideLibrary bool) string {
	if origin == "altmount" && !targetInsideLibrary && plexVisibleTarget != "" {
		return filepath.Dir(plexVisibleTarget)
	}
	return plexVisibleTarget
}

func (store *Store) ManagedFile(ctx context.Context, id uuid.UUID) (ManagedFile, error) {
	items, err := store.managedFiles(ctx, &id, nil, 1)
	if err != nil {
		return ManagedFile{}, err
	}
	if len(items) == 0 {
		return ManagedFile{}, ErrNotFound
	}
	return items[0], nil
}

func (store *Store) managedFiles(ctx context.Context, id, mediaID *uuid.UUID, limit int) ([]ManagedFile, error) {
	return store.managedFilesPage(ctx, id, mediaID, limit, 0)
}

func (store *Store) managedFilesPage(ctx context.Context, id, mediaID *uuid.UUID, limit, offset int) ([]ManagedFile, error) {
	if limit < 1 || limit > 500 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	var idValue any
	if id != nil {
		idValue = id.String()
	}
	var mediaIDValue any
	if mediaID != nil {
		mediaIDValue = mediaID.String()
	}
	rows, err := store.Pool.Query(ctx, `SELECT item.id::text,item.media_id::text,item.media_kind,item.title,item.year,item.root_name,item.destination_relative,
		item.source_relative,item.plex_visible_target,item.state,item.generation,item.plex_confirmed,
		item.verified_at,item.displaced_at,item.removed_at,item.variant,item.origin,item.quality_profile,
		item.quality_evidence_state,item.quality_evidence,item.source_size_bytes,item.source_modified_at,
		item.original_source_root,item.adoption_batch_id,item.plex_provider_guid,item.plex_target_inside_library,item.root_id,item.edition
		FROM (
			SELECT version.id AS id,media.id AS media_id,media.kind AS media_kind,media.title,media.year,
				root.name AS root_name,link.destination_relative,version.source_relative,
				root.plex_visible_root || '/' || link.destination_relative AS plex_visible_target,
				version.state,version.generation,(confirmation.provider_namespace IS NOT NULL) AS plex_confirmed,
				version.verified_at,version.displaced_at,removal.removed_at,workflow.variant,'altmount'::text AS origin,
				profile.name AS quality_profile,
				CASE WHEN asset.media_info IS NOT NULL THEN 'media_info' WHEN observation.id IS NOT NULL THEN 'release_evidence' ELSE 'unassessed' END AS quality_evidence_state,
				COALESCE(asset.media_info,observation.normalized_facts,'{}'::jsonb) AS quality_evidence,
				asset.size_bytes AS source_size_bytes,NULL::timestamptz AS source_modified_at,''::text AS original_source_root,
				NULL::text AS adoption_batch_id,
				COALESCE(confirmation.provider_namespace || '://' || confirmation.provider_value,'') AS plex_provider_guid,
				(version.plex_visible_target = root.plex_visible_root OR version.plex_visible_target LIKE root.plex_visible_root || '/%') AS plex_target_inside_library,
				COALESCE(version.verified_at,workflow.updated_at) AS sort_at,root.id::text AS root_id,root.edition
			FROM library_link_versions version
			JOIN library_links link ON link.id=version.library_link_id
			JOIN library_roots root ON root.id=link.root_id
			JOIN workflows workflow ON workflow.id=version.workflow_id
			JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
			JOIN media_items media ON media.id=workflow.media_id
			JOIN altmount_output_assets asset ON asset.id=version.source_asset_id
			LEFT JOIN release_candidates candidate ON candidate.id=workflow.selected_release_id
			LEFT JOIN release_observations observation ON observation.id=candidate.observation_id
			LEFT JOIN LATERAL (
				SELECT item.provider_namespace,item.provider_value FROM plex_confirmations item
				WHERE item.link_version_id=version.id ORDER BY item.confirmed_at DESC LIMIT 1
			) confirmation ON true
			LEFT JOIN library_link_removals removal ON removal.version_id=version.id
			UNION ALL
			SELECT adopted.id,media.id,media.kind,media.title,media.year,root.name,
				adopted.destination_relative,adopted.original_relative,adopted.plex_observed_path,
				adopted.state,1,true,adopted.verified_at,adopted.displaced_at,adopted.purged_at,
				adopted.variant,'adoption'::text,profile.name,adopted.quality_evidence_state,
				adopted.quality_evidence,adopted.source_size,to_timestamp(adopted.source_modtime_ns / 1000000000.0),
				adopted.original_source_root,adopted.adoption_batch_id::text,adopted.provider_guid,true,adopted.verified_at,root.id::text,root.edition
			FROM adopted_files adopted
			JOIN media_items media ON media.id=adopted.media_id
			JOIN library_roots root ON root.id=adopted.root_id
			JOIN quality_profiles profile ON profile.id=adopted.quality_profile_id
		) item
		WHERE ($1::uuid IS NULL OR item.id=$1::uuid) AND ($2::uuid IS NULL OR item.media_id=$2::uuid)
		ORDER BY CASE item.state WHEN 'current' THEN 0 WHEN 'verified' THEN 1 WHEN 'publishing' THEN 2 ELSE 3 END,
			item.sort_at DESC,item.id::text
		LIMIT $3 OFFSET $4`, idValue, mediaIDValue, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ManagedFile{}
	for rows.Next() {
		var item ManagedFile
		var idText, mediaText, rootText string
		var adoptionBatchText *string
		var year *int16
		var qualityEvidence []byte
		if err := rows.Scan(&idText, &mediaText, &item.MediaKind, &item.Title, &year, &item.RootName, &item.DestinationRelative, &item.SourceRelative, &item.PlexVisibleTarget, &item.State, &item.Generation, &item.PlexConfirmed, &item.VerifiedAt, &item.DisplacedAt, &item.RemovedAt, &item.Variant, &item.Origin, &item.QualityProfile, &item.QualityEvidenceState, &qualityEvidence, &item.SourceSizeBytes, &item.SourceModifiedAt, &item.OriginalSourceRoot, &adoptionBatchText, &item.PlexProviderGUID, &item.PlexTargetInsideLibrary, &rootText, &item.Edition); err != nil {
			return nil, err
		}
		item.PlexVisibleTarget = managedPublicationPath(item.Origin, item.PlexVisibleTarget, item.PlexTargetInsideLibrary)
		item.ID, _ = uuid.Parse(idText)
		item.MediaID, _ = uuid.Parse(mediaText)
		item.RootID, _ = uuid.Parse(rootText)
		if year != nil {
			converted := uint16(*year)
			item.Year = &converted
		}
		item.QualityEvidence = append(json.RawMessage(nil), qualityEvidence...)
		if adoptionBatchText != nil {
			parsed, parseErr := uuid.Parse(*adoptionBatchText)
			if parseErr != nil {
				return nil, parseErr
			}
			item.AdoptionBatchID = &parsed
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
