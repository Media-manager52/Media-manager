package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/workflows"
)

type ManualEpisode struct {
	Number     uint16 `json:"number"`
	ProviderID string `json:"provider_episode_id,omitempty"`
	Title      string `json:"title,omitempty"`
	AirDate    string `json:"air_date,omitempty"`
}

type ManualSeason struct {
	Number            uint16          `json:"number"`
	Episodes          []ManualEpisode `json:"episodes"`
	Monitored         bool            `json:"monitored"`
	SearchImmediately bool            `json:"search_immediately"`
	PreferSeasonPack  bool            `json:"prefer_season_pack"`
}

func (store *Store) ResolveMediaConfiguration(ctx context.Context, kind catalog.MediaKind, rootID, profileID, clientID *uuid.UUID) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	resolvedRoot, err := store.resolveSetting(ctx, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.id=$1 AND root.media_kind=$2 AND root.enabled AND root.plex_library_id IS NOT NULL`, `SELECT root.id::text FROM library_roots root JOIN integration_instances plex ON plex.id=root.plex_instance_id AND plex.kind='plex' AND plex.enabled WHERE root.media_kind=$1 AND root.is_default AND root.enabled AND root.plex_library_id IS NOT NULL ORDER BY root.id LIMIT 1`, kind, rootID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, err
	}
	resolvedProfile, err := store.resolveSetting(ctx, `SELECT id::text FROM quality_profiles WHERE id=$1 AND media_kind=$2 AND enabled`, `SELECT id::text FROM quality_profiles WHERE media_kind=$1 AND is_default AND enabled ORDER BY id LIMIT 1`, kind, profileID)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, err
	}
	var clientText string
	if clientID != nil {
		err = store.Pool.QueryRow(ctx, `SELECT id::text FROM integration_instances WHERE id=$1 AND kind='altmount' AND enabled`, clientID.String()).Scan(&clientText)
	} else {
		err = store.Pool.QueryRow(ctx, `SELECT id::text FROM integration_instances WHERE kind='altmount' AND is_default AND enabled ORDER BY id LIMIT 1`).Scan(&clientText)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, ErrDefaultsMissing
	}
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, err
	}
	resolvedClient, err := uuid.Parse(clientText)
	if err != nil {
		return uuid.UUID{}, uuid.UUID{}, uuid.UUID{}, err
	}
	return resolvedRoot, resolvedProfile, resolvedClient, nil
}

func (store *Store) resolveSetting(ctx context.Context, explicitQuery, defaultQuery string, kind catalog.MediaKind, selected *uuid.UUID) (uuid.UUID, error) {
	var value string
	var err error
	if selected != nil {
		err = store.Pool.QueryRow(ctx, explicitQuery, selected.String(), kind).Scan(&value)
	} else {
		err = store.Pool.QueryRow(ctx, defaultQuery, kind).Scan(&value)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.UUID{}, ErrDefaultsMissing
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	return uuid.Parse(value)
}

func (store *Store) CreateManualMedia(ctx context.Context, item catalog.MediaItem, rootID, profileID, clientID uuid.UUID, seasons []ManualSeason, searchMovie bool, actor string) ([]workflows.Workflow, error) {
	if item.Kind == catalog.KindSeries && len(seasons) == 0 {
		return nil, errors.New("a series add requires at least one season snapshot")
	}
	if item.Kind == catalog.KindMovie && len(seasons) != 0 {
		return nil, errors.New("a movie cannot contain season snapshots")
	}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return nil, err
	}
	defer transaction.Rollback(ctx)
	if err := refuseKnownMedia(ctx, transaction, item); err != nil {
		return nil, err
	}
	needsIndexer := searchMovie
	for _, season := range seasons {
		needsIndexer = needsIndexer || season.Monitored && season.SearchImmediately
	}
	if needsIndexer {
		var available bool
		if err := transaction.QueryRow(ctx, commissionedScopedIndexerSQL, OldBoysMediaAllowed(item)).Scan(&available); err != nil {
			return nil, err
		}
		if !available {
			return nil, refuse("no_commissioned_indexer", "search requires at least one commissioned indexer for this media", "Commission and enable an indexer that serves this media (GET /api/v1/settings/integrations).")
		}
	}
	if err := insertMediaItem(ctx, transaction, item); err != nil {
		return nil, err
	}
	created := make([]workflows.Workflow, 0, max(1, len(seasons)))
	if item.Kind == catalog.KindMovie {
		workflow := workflows.NewWithClient(item.ID, rootID, profileID, clientID, item.CreatedAt)
		if err := store.insertManualWorkflow(ctx, transaction, workflow, "default", searchMovie); err != nil {
			return nil, err
		}
		created = append(created, workflow)
	} else {
		sort.Slice(seasons, func(i, j int) bool { return seasons[i].Number < seasons[j].Number })
		seenSeasons := make(map[uint16]struct{}, len(seasons))
		for _, season := range seasons {
			if season.Number > 999 {
				return nil, errors.New("season number is outside the supported range")
			}
			if _, duplicate := seenSeasons[season.Number]; duplicate {
				return nil, errors.New("season snapshot is duplicated")
			}
			seenSeasons[season.Number] = struct{}{}
			if len(season.Episodes) == 0 {
				return nil, errors.New("season snapshot has no episodes")
			}
			workflow := workflows.NewWithClient(item.ID, rootID, profileID, clientID, item.CreatedAt)
			variant := workflows.SeasonVariant(season.Number)
			if err := store.insertManualWorkflow(ctx, transaction, workflow, variant, season.Monitored && season.SearchImmediately); err != nil {
				return nil, err
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO season_monitoring(media_id,season_number,monitored,prefer_season_pack,search_immediately,state,updated_at) VALUES($1,$2,$3,$4,$5,'wanted',$6)`, item.ID.String(), int16(season.Number), season.Monitored, season.PreferSeasonPack, season.SearchImmediately, item.CreatedAt); err != nil {
				return nil, err
			}
			expectationID := uuid.NewV7()
			digest, sortedEpisodes, err := manualExpectationDigest(item.ID, season)
			if err != nil {
				return nil, err
			}
			if _, err := transaction.Exec(ctx, `INSERT INTO pack_expectation_sets(id,workflow_id,series_identity,season,source_revision,expectation_digest,created_at,frozen_at) VALUES($1,$2,$3,$4,1,$5,$6,$6)`, expectationID.String(), workflow.ID.String(), seriesIdentity(item), int16(season.Number), digest, item.CreatedAt); err != nil {
				return nil, err
			}
			for _, episode := range sortedEpisodes {
				if _, err := transaction.Exec(ctx, `INSERT INTO pack_expected_episodes(expectation_id,season,episode,provider_episode_id,title,air_date) VALUES($1,$2,$3,NULLIF($4,''),$5,NULLIF($6,'')::date)`, expectationID.String(), int16(season.Number), int16(episode.Number), strings.TrimSpace(episode.ProviderID), strings.TrimSpace(episode.Title), strings.TrimSpace(episode.AirDate)); err != nil {
					return nil, err
				}
			}
			created = append(created, workflow)
		}
	}
	detail, _ := json.Marshal(map[string]any{"workflow_ids": created})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'media.created','media',$3,$4,$5)`, uuid.NewV7().String(), actor, item.ID.String(), string(detail), item.CreatedAt); err != nil {
		return nil, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return nil, err
	}
	return created, nil
}

// insertMediaItem adds a catalogue item with its identities and metadata.
// refuseKnownMedia turns a manual add of a title the library already holds
// into a refusal naming that title, instead of a raw unique-index error.
func refuseKnownMedia(ctx context.Context, transaction pgx.Tx, item catalog.MediaItem) error {
	for _, identity := range item.Identities {
		if identity.State != catalog.IdentityVerified {
			continue
		}
		var mediaText string
		var deleted bool
		err := transaction.QueryRow(ctx, `SELECT identity.media_id::text,media.deleted_at IS NOT NULL FROM external_identities identity JOIN media_items media ON media.id=identity.media_id WHERE identity.media_kind=$1 AND identity.namespace=$2 AND identity.value=$3 AND identity.state='verified'`, item.Kind, identity.Namespace, identity.Value).Scan(&mediaText, &deleted)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if deleted {
			return refuse("media_removed", "this title was removed from the library earlier and cannot be added again as new", "Media "+mediaText+" is archived or in the recycle bin.")
		}
		return refuse("media_exists", "this title is already in the library", "Open GET /api/v1/media/"+mediaText+" and add searches or seasons there.")
	}
	return nil
}

func insertMediaItem(ctx context.Context, transaction pgx.Tx, item catalog.MediaItem) error {
	var year any
	if item.Year != nil {
		year = int16(*item.Year)
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO media_items(id,kind,title,year,revision,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, item.ID.String(), item.Kind, item.Title, year, int64(item.Revision), item.CreatedAt, item.UpdatedAt); err != nil {
		return err
	}
	for _, identity := range item.Identities {
		if _, err := transaction.Exec(ctx, `INSERT INTO external_identities(id,media_id,media_kind,namespace,value,state,source,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, uuid.NewV7().String(), item.ID.String(), item.Kind, identity.Namespace, identity.Value, identity.State, identity.Source, item.CreatedAt); err != nil {
			return err
		}
	}
	return persistMetadata(ctx, transaction, item.ID, item.Metadata, item.CreatedAt)
}
