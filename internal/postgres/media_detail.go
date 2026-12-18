package postgres

import (
	"context"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

type MediaSeason struct {
	Number            uint16 `json:"number"`
	Monitored         bool   `json:"monitored"`
	PreferSeasonPack  bool   `json:"prefer_season_pack"`
	SearchImmediately bool   `json:"search_immediately"`
	State             string `json:"state"`
	ExpectedEpisodes  int    `json:"expected_episodes"`
	ReleasedEpisodes  int    `json:"released_episodes"`
	FutureEpisodes    int    `json:"future_episodes"`
	// UndatedEpisodes have no provider air date yet. They are neither released
	// nor future, so they never make a season look like it is airing.
	UndatedEpisodes int        `json:"undated_episodes"`
	WorkflowID      *uuid.UUID `json:"workflow_id,omitempty"`
	WorkflowState   string     `json:"workflow_state,omitempty"`
	WaitingReason   string     `json:"waiting_reason,omitempty"`
	LastSearchAt    *time.Time `json:"last_search_at,omitempty"`
	NextSearchAt    *time.Time `json:"next_search_at,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
	// Episodes is the frozen provider expectation for the season workflow:
	// numbers, titles, and air dates only. Per-episode acquisition state is
	// derived from workflows and files, never stored here.
	Episodes []MediaEpisode `json:"episodes"`
}

// MediaEpisode is one expected episode of a monitored season.
type MediaEpisode struct {
	Number  uint16     `json:"number"`
	Title   string     `json:"title,omitempty"`
	AirDate *time.Time `json:"air_date,omitempty"`
}

type MediaDetail struct {
	Media     catalog.MediaItem `json:"media"`
	Workflows []WorkflowSummary `json:"workflows"`
	Seasons   []MediaSeason     `json:"seasons"`
	Files     []ManagedFile     `json:"files"`
}

func (store *Store) MediaDetail(ctx context.Context, mediaID uuid.UUID) (MediaDetail, error) {
	item, err := store.GetMedia(ctx, mediaID)
	if err != nil {
		return MediaDetail{}, err
	}
	result := MediaDetail{Media: item, Workflows: []WorkflowSummary{}, Seasons: []MediaSeason{}, Files: []ManagedFile{}}
	result.Workflows, err = store.workflowSummaries(ctx, 500, false, &mediaID, nil)
	if err != nil {
		return MediaDetail{}, err
	}
	result.Files, err = store.managedFiles(ctx, nil, &mediaID, 500)
	if err != nil {
		return MediaDetail{}, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT monitoring.season_number,monitoring.monitored,monitoring.prefer_season_pack,monitoring.search_immediately,monitoring.state,
		COALESCE(expectation.expected_episodes,0),COALESCE(expectation.released_episodes,0),COALESCE(expectation.future_episodes,0),COALESCE(expectation.undated_episodes,0),workflow.id::text,COALESCE(workflow.state,''),COALESCE(workflow.attention_detail,''),search_state.last_search_at,search_state.next_search_at,monitoring.updated_at
		FROM season_monitoring monitoring
		LEFT JOIN LATERAL (
			SELECT item.id,item.state,item.attention_detail FROM workflows item
			WHERE item.media_id=monitoring.media_id AND item.variant='season:' || lpad(monitoring.season_number::text,GREATEST(2,length(monitoring.season_number::text)),'0')
			-- A cancelled duplicate never hides the workflow that still owns the season.
			ORDER BY item.state='cancelled',item.updated_at DESC,item.id DESC LIMIT 1
		) workflow ON true
		LEFT JOIN LATERAL (
			-- Counted from the same newest frozen expectation the episode list shows.
			SELECT count(*)::int AS expected_episodes,
				count(*) FILTER (WHERE episode.air_date < CURRENT_DATE)::int AS released_episodes,
				count(*) FILTER (WHERE episode.air_date >= CURRENT_DATE)::int AS future_episodes,
				count(*) FILTER (WHERE episode.air_date IS NULL)::int AS undated_episodes
			FROM pack_expected_episodes episode
			WHERE episode.expectation_id=(
				SELECT set_row.id FROM pack_expectation_sets set_row
				WHERE set_row.workflow_id=workflow.id
				ORDER BY set_row.frozen_at DESC,set_row.id DESC LIMIT 1)
		) expectation ON true
		LEFT JOIN LATERAL (
			SELECT max(run.started_at) AS last_search_at,
				(SELECT min(event.available_at) FROM outbox_events event
					WHERE event.event_type='workflow.search_requested' AND event.completed_at IS NULL
					AND event.aggregate_id IN (
						SELECT candidate.id FROM workflows candidate
						WHERE candidate.media_id=monitoring.media_id
						AND (candidate.variant='season:' || lpad(monitoring.season_number::text,GREATEST(2,length(monitoring.season_number::text)),'0')
							OR candidate.variant LIKE 'season:' || lpad(monitoring.season_number::text,GREATEST(2,length(monitoring.season_number::text)),'0') || ':episode:%')
					)
				) AS next_search_at
			FROM search_runs run
			JOIN workflows scoped ON scoped.id=run.workflow_id
			WHERE scoped.media_id=monitoring.media_id
			AND (scoped.variant='season:' || lpad(monitoring.season_number::text,GREATEST(2,length(monitoring.season_number::text)),'0')
				OR scoped.variant LIKE 'season:' || lpad(monitoring.season_number::text,GREATEST(2,length(monitoring.season_number::text)),'0') || ':episode:%')
		) search_state ON true
		WHERE monitoring.media_id=$1 ORDER BY monitoring.season_number`, mediaID.String())
	if err != nil {
		return MediaDetail{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var season MediaSeason
		var number int16
		var workflowText *string
		if err := rows.Scan(&number, &season.Monitored, &season.PreferSeasonPack, &season.SearchImmediately, &season.State, &season.ExpectedEpisodes, &season.ReleasedEpisodes, &season.FutureEpisodes, &season.UndatedEpisodes, &workflowText, &season.WorkflowState, &season.WaitingReason, &season.LastSearchAt, &season.NextSearchAt, &season.UpdatedAt); err != nil {
			return MediaDetail{}, err
		}
		season.Number = uint16(number)
		season.Episodes = []MediaEpisode{}
		if workflowText != nil {
			parsed, parseErr := uuid.Parse(*workflowText)
			if parseErr != nil {
				return MediaDetail{}, parseErr
			}
			season.WorkflowID = &parsed
		}
		result.Seasons = append(result.Seasons, season)
	}
	if err := rows.Err(); err != nil {
		return MediaDetail{}, err
	}
	rows.Close()
	for index := range result.Seasons {
		if result.Seasons[index].WorkflowID == nil {
			continue
		}
		episodes, err := store.seasonEpisodes(ctx, *result.Seasons[index].WorkflowID)
		if err != nil {
			return MediaDetail{}, err
		}
		result.Seasons[index].Episodes = episodes
	}
	return result, nil
}

// seasonEpisodes returns each expected episode once, from the most recently
// frozen expectation of the season workflow.
func (store *Store) seasonEpisodes(ctx context.Context, workflowID uuid.UUID) ([]MediaEpisode, error) {
	// Only the newest frozen expectation counts, exactly as acquisition uses
	// it: an episode dropped by a later correction must not linger as missing.
	rows, err := store.Pool.Query(ctx, `SELECT episode.episode,episode.title,episode.air_date
		FROM pack_expected_episodes episode
		WHERE episode.expectation_id=(
			SELECT set_row.id FROM pack_expectation_sets set_row
			WHERE set_row.workflow_id=$1
			ORDER BY set_row.frozen_at DESC,set_row.id DESC LIMIT 1)
		ORDER BY episode.episode`, workflowID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	episodes := []MediaEpisode{}
	for rows.Next() {
		var number int16
		var episode MediaEpisode
		if err := rows.Scan(&number, &episode.Title, &episode.AirDate); err != nil {
			return nil, err
		}
		episode.Number = uint16(number)
		episodes = append(episodes, episode)
	}
	return episodes, rows.Err()
}
