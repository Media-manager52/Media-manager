package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/workflows"
)

const AdoptedReplacementConfirmation = "REPLACE ADOPTED FILE AFTER PLEX VERIFICATION"

var ErrAdoptedReplacementConfirmationRequired = errors.New("exact adopted-file replacement confirmation is required")

func (store *Store) CreateManualWorkflowForExisting(ctx context.Context, item catalog.MediaItem, rootID, profileID, clientID uuid.UUID, season *ManualSeason, search bool, adoptedReplacementConfirmation, actor string, now time.Time) (workflows.Workflow, error) {
	if item.Kind == catalog.KindMovie && season != nil || item.Kind == catalog.KindSeries && season == nil {
		return workflows.Workflow{}, errors.New("workflow scope does not match the media kind")
	}
	variant := "default"
	if season != nil {
		if season.Number > 999 || len(season.Episodes) == 0 {
			return workflows.Workflow{}, errors.New("series workflow requires a valid exact season snapshot")
		}
		variant = workflows.SeasonVariant(season.Number)
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return workflows.Workflow{}, err
	}
	defer transaction.Rollback(ctx)
	if search {
		var available bool
		if err := transaction.QueryRow(ctx, commissionedScopedIndexerSQL, OldBoysMediaAllowed(item)).Scan(&available); err != nil {
			return workflows.Workflow{}, err
		}
		if !available {
			return workflows.Workflow{}, refuse("no_commissioned_indexer", "search requires at least one commissioned indexer for this media", "Commission and enable an indexer that serves this media (GET /api/v1/settings/integrations).")
		}
	}
	var kind catalog.MediaKind
	var deletedAt *time.Time
	if err := transaction.QueryRow(ctx, `SELECT kind,deleted_at FROM media_items WHERE id=$1 FOR UPDATE`, item.ID.String()).Scan(&kind, &deletedAt); errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrNotFound
	} else if err != nil {
		return workflows.Workflow{}, err
	}
	if deletedAt != nil || kind != item.Kind {
		return workflows.Workflow{}, errors.New("media is not active")
	}
	// The root's edition scopes everything below: adopted files and their
	// adoption belong to the standard edition, and a 4K root keeps its own
	// copy next to it.
	var edition string
	if err := transaction.QueryRow(ctx, `SELECT edition FROM library_roots WHERE id=$1`, rootID.String()).Scan(&edition); errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrDefaultsMissing
	} else if err != nil {
		return workflows.Workflow{}, err
	}
	var adoptionMonitoringReserved bool
	if err := transaction.QueryRow(ctx, `SELECT $3='standard' AND EXISTS(SELECT 1 FROM adoption_items adoption_item JOIN adoption_batches batch ON batch.id=adoption_item.batch_id WHERE adoption_item.media_id=$1 AND adoption_item.variant=$2 AND adoption_item.review_state='approved' AND COALESCE(adoption_item.monitoring_enabled,false) AND batch.state='executing')`, item.ID.String(), variant, edition).Scan(&adoptionMonitoringReserved); err != nil {
		return workflows.Workflow{}, err
	}
	if adoptionMonitoringReserved {
		return workflows.Workflow{}, errors.New("reviewed adoption monitoring owns this scope until Plex verification finishes")
	}
	var adoptedLifecycleActive bool
	if err := transaction.QueryRow(ctx, `SELECT $3='standard' AND EXISTS(SELECT 1 FROM adopted_files WHERE media_id=$1 AND variant=$2 AND state IN ('recycle_planned','retained','restore_confirming','restore_attention'))`, item.ID.String(), variant, edition).Scan(&adoptedLifecycleActive); err != nil {
		return workflows.Workflow{}, err
	}
	if adoptedLifecycleActive {
		return workflows.Workflow{}, errors.New("an adopted-file replacement or restore lifecycle is already active")
	}
	var upgradesEnabled, hasCurrentLink bool
	if err := transaction.QueryRow(ctx, `SELECT upgrades_enabled FROM quality_profiles WHERE id=$1 AND media_kind=$2 AND enabled`, profileID.String(), item.Kind).Scan(&upgradesEnabled); errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrDefaultsMissing
	} else if err != nil {
		return workflows.Workflow{}, err
	}
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM library_link_versions version JOIN workflows workflow ON workflow.id=version.workflow_id
		WHERE workflow.media_id=$1 AND workflow.variant=$2 AND workflow.edition=$3 AND version.state='current'
	)`, item.ID.String(), variant, edition).Scan(&hasCurrentLink); err != nil {
		return workflows.Workflow{}, err
	}
	type adoptedCurrent struct {
		id                  uuid.UUID
		destinationRelative string
		size, modtimeNS     int64
	}
	rows, err := transaction.Query(ctx, `SELECT id::text,destination_relative,source_size,source_modtime_ns FROM adopted_files WHERE $3='standard' AND media_id=$1 AND variant=$2 AND state='current' ORDER BY id FOR UPDATE`, item.ID.String(), variant, edition)
	if err != nil {
		return workflows.Workflow{}, err
	}
	var adoptedFiles []adoptedCurrent
	for rows.Next() {
		var current adoptedCurrent
		var idText string
		if err := rows.Scan(&idText, &current.destinationRelative, &current.size, &current.modtimeNS); err != nil {
			rows.Close()
			return workflows.Workflow{}, err
		}
		current.id, _ = uuid.Parse(idText)
		adoptedFiles = append(adoptedFiles, current)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return workflows.Workflow{}, err
	}
	rows.Close()
	hasCurrent := hasCurrentLink || len(adoptedFiles) > 0
	if hasCurrent && !upgradesEnabled {
		return workflows.Workflow{}, refuse("upgrades_disabled", "upgrades are disabled for the selected quality profile", "The title already has a file in this scope; choose a quality profile with upgrades enabled to look for a better one.")
	}
	var openWorkflow string
	if err := transaction.QueryRow(ctx, `SELECT id::text FROM workflows WHERE media_id=$1 AND variant=$2 AND edition=$3 AND terminal_at IS NULL LIMIT 1`, item.ID.String(), variant, edition).Scan(&openWorkflow); err == nil {
		return workflows.Workflow{}, refuse("workflow_already_open", "this scope already has open work", "Open GET /api/v1/workflows/"+openWorkflow+" and use its available_actions (for example search) instead.")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, err
	}
	if len(adoptedFiles) > 0 && adoptedReplacementConfirmation != AdoptedReplacementConfirmation {
		return workflows.Workflow{}, ErrAdoptedReplacementConfirmationRequired
	}
	workflow := workflows.NewWithClient(item.ID, rootID, profileID, clientID, now)
	if err := store.insertManualWorkflow(ctx, transaction, workflow, variant, search); err != nil {
		return workflows.Workflow{}, err
	}
	for _, adopted := range adoptedFiles {
		if _, err := transaction.Exec(ctx, `INSERT INTO adopted_replacement_authorizations(workflow_id,adopted_file_id,destination_relative,source_size,source_modtime_ns,authorized_by,authorized_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, workflow.ID.String(), adopted.id.String(), adopted.destinationRelative, adopted.size, adopted.modtimeNS, actor, now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
	}
	if season != nil {
		if _, err := transaction.Exec(ctx, `INSERT INTO season_monitoring(media_id,season_number,monitored,prefer_season_pack,search_immediately,state,updated_at) VALUES($1,$2,$3,$4,$5,'wanted',$6) ON CONFLICT(media_id,season_number) DO UPDATE SET monitored=EXCLUDED.monitored,prefer_season_pack=EXCLUDED.prefer_season_pack,search_immediately=EXCLUDED.search_immediately,state='wanted',updated_at=EXCLUDED.updated_at`, item.ID.String(), int16(season.Number), season.Monitored, season.PreferSeasonPack, season.SearchImmediately, now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
		digest, sortedEpisodes, err := manualExpectationDigest(item.ID, *season)
		if err != nil {
			return workflows.Workflow{}, err
		}
		expectationID := uuid.NewV7()
		if _, err := transaction.Exec(ctx, `INSERT INTO pack_expectation_sets(id,workflow_id,series_identity,season,source_revision,expectation_digest,created_at,frozen_at) VALUES($1,$2,$3,$4,1,$5,$6,$6)`, expectationID.String(), workflow.ID.String(), seriesIdentity(item), int16(season.Number), digest, now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
		for _, episode := range sortedEpisodes {
			if _, err := transaction.Exec(ctx, `INSERT INTO pack_expected_episodes(expectation_id,season,episode,provider_episode_id,title,air_date) VALUES($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,'')::date)`, expectationID.String(), int16(season.Number), int16(episode.Number), strings.TrimSpace(episode.ProviderID), strings.TrimSpace(episode.Title), strings.TrimSpace(episode.AirDate)); err != nil {
				return workflows.Workflow{}, err
			}
		}
	}
	detail, _ := json.Marshal(map[string]any{"workflow_id": workflow.ID, "variant": variant, "search_immediately": search, "adopted_replacement_authorizations": len(adoptedFiles)})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'workflow.created','media',$3,$4,$5)`, uuid.NewV7().String(), actor, item.ID.String(), string(detail), now.UTC()); err != nil {
		return workflows.Workflow{}, err
	}
	return workflow, transaction.Commit(ctx)
}
