package postgres

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/workflows"
)

// BrowseEpisodeNumbering uses the same frozen expectation as the season
// workflow. Browsing an unsaved season never creates a workflow.
func (store *Store) BrowseEpisodeNumbering(ctx context.Context, mediaID uuid.UUID, season uint16) (packs.EpisodeNumbering, error) {
	var id string
	err := store.Pool.QueryRow(ctx, `SELECT id::text FROM workflows
 WHERE media_id=$1 AND variant=$2 AND state <> 'cancelled'
 ORDER BY (terminal_at IS NULL) DESC,updated_at DESC,id DESC LIMIT 1`, mediaID.String(), workflows.SeasonVariant(season)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return packs.EpisodeNumbering{}, nil
	}
	if err != nil {
		return packs.EpisodeNumbering{}, err
	}
	workflowID, err := uuid.Parse(id)
	if err != nil {
		return packs.EpisodeNumbering{}, err
	}
	return store.WorkflowEpisodeNumbering(ctx, workflowID)
}

// WorkflowEpisodeNumbering maps a date/year-named release only from the
// selected season's frozen snapshot. It no longer requires every catalog
// season to have a workflow: shows such as long-running daily programmes often
// have only a handful of frozen seasons. The selected season's calendar year
// must not be shared with another frozen season, so two overlapping snapshots
// cannot make a date ambiguous. A child must still match its parent's frozen episode
// facts, and a partial or drifting selected snapshot keeps the canonical-only
// path. No live metadata lookup is performed.
func (store *Store) WorkflowEpisodeNumbering(ctx context.Context, workflowID uuid.UUID) (packs.EpisodeNumbering, error) {
	expectation, series, season, selected, err := store.PackExpectation(ctx, workflowID)
	if err == ErrNotFound {
		return packs.EpisodeNumbering{}, nil
	}
	if err != nil {
		return packs.EpisodeNumbering{}, err
	}
	var mediaText string
	var revision int64
	if err = store.Pool.QueryRow(ctx, `SELECT workflow.media_id::text,expectation.source_revision FROM workflows workflow JOIN pack_expectation_sets expectation ON expectation.id=$2 WHERE workflow.id=$1`, workflowID.String(), expectation.String()).Scan(&mediaText, &revision); err != nil {
		return packs.EpisodeNumbering{}, err
	}
	mediaID, _ := uuid.Parse(mediaText)
	metadata, err := store.metadata(ctx, mediaID)
	if err != nil {
		return packs.EpisodeNumbering{}, err
	}
	if metadata == nil {
		return packs.EpisodeNumbering{}, nil
	}
	rows, err := store.Pool.Query(ctx, `WITH latest AS (
 SELECT DISTINCT ON (expectation.season) expectation.id,expectation.season,expectation.series_identity,expectation.source_revision
 FROM pack_expectation_sets expectation JOIN workflows workflow ON workflow.id=expectation.workflow_id
 WHERE workflow.media_id=$1 AND expectation.season>0 AND workflow.variant ~ '^season:[0-9]+$'
 ORDER BY expectation.season,(workflow.terminal_at IS NULL) DESC,expectation.frozen_at DESC,expectation.id DESC)
 SELECT latest.season,latest.series_identity,latest.source_revision,expected.episode,COALESCE(expected.provider_episode_id,''),expected.title,COALESCE(expected.air_date::text,'')
 FROM latest JOIN pack_expected_episodes expected ON expected.expectation_id=latest.id ORDER BY latest.season,expected.episode`, mediaText)
	if err != nil {
		return packs.EpisodeNumbering{}, err
	}
	defer rows.Close()
	snapshots := map[uint16][]packs.ExpectedEpisode{}
	var selectedRevision int64
	for rows.Next() {
		var s, e int16
		var id string
		var r int64
		var item packs.ExpectedEpisode
		if err = rows.Scan(&s, &id, &r, &e, &item.ProviderEpisodeID, &item.Title, &item.AirDate); err != nil {
			return packs.EpisodeNumbering{}, err
		}
		if id != series {
			return packs.EpisodeNumbering{}, nil
		}
		item.Key = packs.EpisodeKey{SeriesID: id, Season: uint16(s), Episode: uint16(e)}
		snapshots[uint16(s)] = append(snapshots[uint16(s)], item)
		if uint16(s) == season {
			selectedRevision = r
		}
	}
	if err = rows.Err(); err != nil {
		return packs.EpisodeNumbering{}, err
	}
	if selectedRevision != revision {
		return packs.EpisodeNumbering{}, nil
	}
	selectedSnapshot, ok := snapshots[season]
	if !ok {
		return packs.EpisodeNumbering{}, nil
	}
	if !annualSeasonYearUnique(snapshots, season) {
		return packs.EpisodeNumbering{}, nil
	}
	result := packs.AnnualEpisodeNumbering(season, selectedSnapshot)
	if result.Year == 0 {
		return packs.EpisodeNumbering{}, nil
	}
	for _, e := range selected {
		found := false
		for _, parent := range snapshots[season] {
			if parent == e {
				found = true
				break
			}
		}
		if !found {
			return packs.EpisodeNumbering{}, nil
		}
	}
	return result, nil
}

// annualSeasonYearUnique reports whether the selected season has one calendar
// year that no other frozen season shares. Another pair of seasons sharing a
// year does not make this season's dates ambiguous.
func annualSeasonYearUnique(snapshots map[uint16][]packs.ExpectedEpisode, season uint16) bool {
	year := packs.SeasonAirYear(snapshots[season])
	if year == 0 {
		return false
	}
	for other, snapshot := range snapshots {
		if other != season && packs.SeasonAirYear(snapshot) == year {
			return false
		}
	}
	return true
}
