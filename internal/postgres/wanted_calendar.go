package postgres

import (
	"context"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

type WantedItem struct {
	WorkflowID      uuid.UUID         `json:"workflow_id"`
	MediaID         uuid.UUID         `json:"media_id"`
	MediaKind       catalog.MediaKind `json:"media_kind"`
	Title           string            `json:"title"`
	Year            *uint16           `json:"year,omitempty"`
	Variant         string            `json:"variant"`
	Gap             string            `json:"gap"`
	CurrentState    string            `json:"current_state"`
	TargetProfile   string            `json:"target_profile"`
	UpgradesEnabled bool              `json:"upgrades_enabled"`
	AttentionDetail string            `json:"attention_detail,omitempty"`
	// OwnerActionRequired mirrors WorkflowSummary.OwnerActionRequired for the
	// wanted read model so every owner-facing list shares one predicate.
	OwnerActionRequired bool      `json:"owner_action_required"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type CalendarEntry struct {
	MediaID       uuid.UUID         `json:"media_id"`
	MediaKind     catalog.MediaKind `json:"media_kind"`
	MediaTitle    string            `json:"media_title"`
	PosterURL     string            `json:"poster_url,omitempty"`
	BackdropURL   string            `json:"backdrop_url,omitempty"`
	WorkflowID    uuid.UUID         `json:"workflow_id"`
	Variant       string            `json:"variant"`
	Season        uint16            `json:"season"`
	Episode       uint16            `json:"episode"`
	EpisodeTitle  string            `json:"episode_title,omitempty"`
	AirDate       time.Time         `json:"air_date"`
	Monitored     bool              `json:"monitored"`
	WorkflowState string            `json:"workflow_state"`
}

func (store *Store) ListCalendar(ctx context.Context, from, to time.Time, limit int) ([]CalendarEntry, error) {
	if limit < 1 || limit > 1000 {
		limit = 500
	}
	rows, err := store.Pool.Query(ctx, `SELECT item.media_id,media_kind,media_title,workflow_id,variant,season,episode,episode_title,air_date,monitored,workflow_state,COALESCE(metadata.data->>'poster_url',''),COALESCE(metadata.data->>'backdrop_url','') FROM (
		SELECT DISTINCT ON (media.id,episode.season,episode.episode) media.id::text AS media_id,media.kind AS media_kind,media.title AS media_title,workflow.id::text AS workflow_id,workflow.variant,episode.season,episode.episode,episode.title AS episode_title,episode.air_date,monitoring.monitored,workflow.state AS workflow_state,expectation.frozen_at
		FROM pack_expected_episodes episode
		JOIN pack_expectation_sets expectation ON expectation.id=episode.expectation_id
		JOIN workflows workflow ON workflow.id=expectation.workflow_id
		JOIN media_items media ON media.id=workflow.media_id
		JOIN season_monitoring monitoring ON monitoring.media_id=media.id AND monitoring.season_number=episode.season
		WHERE episode.air_date BETWEEN $1::date AND $2::date AND media.deleted_at IS NULL
		-- One row per episode even when its season workflow and its own episode
		-- workflow both expect it: a live workflow before a cancelled one, a
		-- Plex-confirmed one first, then the episode's own workflow, then the
		-- newest snapshot.
		ORDER BY media.id,episode.season,episode.episode,workflow.state='cancelled',workflow.state<>'plex_confirmed',workflow.variant NOT LIKE '%:episode:%',expectation.frozen_at DESC,workflow.id
		) item LEFT JOIN media_metadata metadata ON metadata.media_id=item.media_id::uuid ORDER BY air_date,media_title,season,episode LIMIT $3`, from.UTC(), to.UTC(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CalendarEntry{}
	for rows.Next() {
		var item CalendarEntry
		var mediaText, workflowText string
		var season, episode int16
		if err := rows.Scan(&mediaText, &item.MediaKind, &item.MediaTitle, &workflowText, &item.Variant, &season, &episode, &item.EpisodeTitle, &item.AirDate, &item.Monitored, &item.WorkflowState, &item.PosterURL, &item.BackdropURL); err != nil {
			return nil, err
		}
		item.MediaID, _ = uuid.Parse(mediaText)
		item.WorkflowID, _ = uuid.Parse(workflowText)
		item.Season, item.Episode = uint16(season), uint16(episode)
		result = append(result, item)
	}
	return result, rows.Err()
}

func (store *Store) ListWanted(ctx context.Context, limit int) ([]WantedItem, error) {
	return store.ListWantedPage(ctx, limit, 0)
}

func (store *Store) ListWantedPage(ctx context.Context, limit, offset int) ([]WantedItem, error) {
	if offset < 0 {
		offset = 0
	}
	rows, err := store.Pool.Query(ctx, `SELECT workflow.id::text,media.id::text,media.kind,media.title,media.year,workflow.variant,
		CASE WHEN current_link.present THEN 'upgrade' ELSE 'missing' END,workflow.state,profile.name,profile.upgrades_enabled,
		COALESCE(workflow.attention_detail,''),
		(workflow.state IN ('needs_attention','blocked','quarantined','transport_unknown') OR (workflow.state='waiting' AND EXISTS(SELECT 1 FROM workflow_retry_discovery discovery WHERE discovery.workflow_id=workflow.id AND discovery.state='ready'))),
		workflow.updated_at
		FROM workflows workflow
		JOIN media_items media ON media.id=workflow.media_id
		JOIN quality_profiles profile ON profile.id=workflow.quality_profile_id
		LEFT JOIN LATERAL (
			SELECT true AS present FROM (
				SELECT published_workflow.media_id,published_workflow.variant,published_workflow.edition
				FROM library_link_versions version
				JOIN workflows published_workflow ON published_workflow.id=version.workflow_id
				WHERE version.state='current'
				UNION ALL
				SELECT adopted.media_id,adopted.variant,'standard' FROM adopted_files adopted WHERE adopted.state='current'
			) current_file
			WHERE current_file.media_id=workflow.media_id AND current_file.variant=workflow.variant AND current_file.edition=workflow.edition
			LIMIT 1
		) current_link ON true
		WHERE workflow.terminal_at IS NULL AND media.deleted_at IS NULL
		ORDER BY CASE workflow.state WHEN 'needs_attention' THEN 0 WHEN 'held' THEN 1 WHEN 'blocked' THEN 2 ELSE 3 END,workflow.updated_at DESC,workflow.id
		LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []WantedItem{}
	for rows.Next() {
		var item WantedItem
		var workflowText, mediaText string
		var year *int16
		if err := rows.Scan(&workflowText, &mediaText, &item.MediaKind, &item.Title, &year, &item.Variant, &item.Gap, &item.CurrentState, &item.TargetProfile, &item.UpgradesEnabled, &item.AttentionDetail, &item.OwnerActionRequired, &item.UpdatedAt); err != nil {
			return nil, err
		}
		item.WorkflowID, _ = uuid.Parse(workflowText)
		item.MediaID, _ = uuid.Parse(mediaText)
		if year != nil {
			converted := uint16(*year)
			item.Year = &converted
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
