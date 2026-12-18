package postgres

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/packs"
)

func (store *Store) PackExpectation(ctx context.Context, workflowID uuid.UUID) (uuid.UUID, string, uint16, []packs.ExpectedEpisode, error) {
	var expectationText, seriesID string
	var season int16
	err := store.Pool.QueryRow(ctx, `SELECT id::text,series_identity,season FROM pack_expectation_sets WHERE workflow_id=$1 ORDER BY frozen_at DESC LIMIT 1`, workflowID.String()).Scan(&expectationText, &seriesID, &season)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, "", 0, nil, ErrNotFound
	}
	if err != nil {
		return uuid.UUID{}, "", 0, nil, err
	}
	expectationID, _ := uuid.Parse(expectationText)
	rows, err := store.Pool.Query(ctx, `SELECT season,episode,COALESCE(provider_episode_id,''),title,COALESCE(air_date::text,'') FROM pack_expected_episodes WHERE expectation_id=$1 ORDER BY season,episode`, expectationID.String())
	if err != nil {
		return uuid.UUID{}, "", 0, nil, err
	}
	defer rows.Close()
	var expected []packs.ExpectedEpisode
	for rows.Next() {
		var item packs.ExpectedEpisode
		var itemSeason, itemEpisode int16
		if err := rows.Scan(&itemSeason, &itemEpisode, &item.ProviderEpisodeID, &item.Title, &item.AirDate); err != nil {
			return uuid.UUID{}, "", 0, nil, err
		}
		item.Key = packs.EpisodeKey{SeriesID: seriesID, Season: uint16(itemSeason), Episode: uint16(itemEpisode)}
		expected = append(expected, item)
	}
	return expectationID, seriesID, uint16(season), expected, rows.Err()
}

func (store *Store) PersistPackEvaluation(ctx context.Context, expectationID, inventoryID uuid.UUID, report packs.Report, now time.Time) error {
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var exists bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pack_evaluations WHERE expectation_id=$1 AND inventory_id=$2 AND evaluator_version=2)`, expectationID.String(), inventoryID.String()).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return transaction.Commit(ctx)
	}
	evaluationID := uuid.NewV7()
	digest, err := hex.DecodeString(report.InventoryDigest)
	if err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO pack_evaluations(id,expectation_id,inventory_id,evaluator_version,inventory_digest,verdict,evaluated_at) VALUES($1,$2,$3,2,$4,$5,$6)`, evaluationID.String(), expectationID.String(), inventoryID.String(), digest, report.Verdict, now.UTC()); err != nil {
		return err
	}
	for ordinal, group := range report.Groups {
		databaseGroupID := evaluationID.String() + ":" + group.ID
		if _, err := transaction.Exec(ctx, `INSERT INTO pack_content_groups(id,evaluation_id,ordinal) VALUES($1,$2,$3)`, databaseGroupID, evaluationID.String(), ordinal); err != nil {
			return err
		}
		for _, assetID := range group.AssetIDs {
			if _, err := transaction.Exec(ctx, `INSERT INTO pack_group_assets(group_id,asset_id) VALUES($1,$2)`, databaseGroupID, assetID.String()); err != nil {
				return err
			}
		}
		for _, episode := range group.Episodes {
			if _, err := transaction.Exec(ctx, `INSERT INTO pack_group_episodes(group_id,season,episode) VALUES($1,$2,$3)`, databaseGroupID, episode.Season, episode.Episode); err != nil {
				return err
			}
		}
	}
	for _, issue := range report.Issues {
		episodes, _ := json.Marshal(issue.Episodes)
		if _, err := transaction.Exec(ctx, `INSERT INTO pack_issues(id,evaluation_id,code,path,detail,episodes) VALUES($1,$2,$3,NULLIF($4,''),$5,$6)`, uuid.NewV7().String(), evaluationID.String(), issue.Code, issue.Path, issue.Detail, string(episodes)); err != nil {
			return err
		}
	}
	return transaction.Commit(ctx)
}
