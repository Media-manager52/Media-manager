package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
	"github.com/media-manager/media-manager/internal/workflows"
)

var (
	ErrConcurrentModification      = dbcore.ErrConcurrentModification
	ErrNotFound                    = dbcore.ErrNotFound
	ErrInvalidQualityProfilePolicy = errors.New("invalid quality profile policy")
)

const (
	defaultDBMaxConns int32 = 12
	minDBMaxConns     int32 = 2
	maxDBMaxConns     int32 = 100
)

// resolveMaxConns picks the pool limit: DB_MAX_CONNS (2..100) when valid,
// else a pool_max_conns explicitly set in databaseURL, else 12.
func resolveMaxConns(envValue, databaseURL string, parsed int32) int32 {
	if value, err := strconv.Atoi(strings.TrimSpace(envValue)); err == nil && value >= int(minDBMaxConns) && value <= int(maxDBMaxConns) {
		return int32(value)
	}
	if strings.Contains(databaseURL, "pool_max_conns") && parsed >= minDBMaxConns && parsed <= maxDBMaxConns {
		return parsed
	}
	return defaultDBMaxConns
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	config.MaxConns = resolveMaxConns(os.Getenv("DB_MAX_CONNS"), databaseURL, config.MaxConns)
	config.MinConns = 1
	config.MaxConnLifetime = 30 * time.Minute
	// The owner read models are wide queries over few rows. PostgreSQL's cost
	// estimate for them crosses the JIT threshold, and compiling then takes
	// seconds while running takes milliseconds. A database URL that sets jit
	// itself keeps its choice.
	if _, set := config.ConnConfig.RuntimeParams["jit"]; !set {
		config.ConnConfig.RuntimeParams["jit"] = "off"
	}
	// Many read models filter with optional parameters ("$3 IS NULL OR
	// workflow.media_id=$3"). After a prepared statement has run a few times
	// PostgreSQL may switch to a generic plan that cannot prune those branches;
	// for the workflow list that plan took a minute instead of milliseconds and
	// ran into the HTTP write timeout. Planning for the actual values costs a
	// few milliseconds. A database URL that sets plan_cache_mode keeps its
	// choice.
	if _, set := config.ConnConfig.RuntimeParams["plan_cache_mode"]; !set {
		config.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return newStore(pool), nil
}

func (store *Store) Close()                         { store.Pool.Close() }
func (store *Store) Ping(ctx context.Context) error { return store.Pool.Ping(ctx) }

func (store *Store) CreateMediaWorkflow(ctx context.Context, item catalog.MediaItem, workflow workflows.Workflow, actor string) error {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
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
	if err := persistMetadata(ctx, transaction, item.ID, item.Metadata, item.CreatedAt); err != nil {
		return err
	}
	var clientID any
	if workflow.DownloadClientID != (uuid.UUID{}) {
		clientID = workflow.DownloadClientID.String()
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflows(id,media_id,state,root_id,quality_profile_id,download_client_id,variant,revision,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,'default',$7,$8,$9)`, workflow.ID.String(), workflow.MediaID.String(), workflow.State, workflow.RootID.String(), workflow.QualityProfileID.String(), clientID, int64(workflow.Revision), workflow.CreatedAt, workflow.UpdatedAt); err != nil {
		return err
	}
	if err := store.insertInitialAcquisitionRound(ctx, transaction, workflow.ID, workflow.MediaID, workflow.QualityProfileID, "default", workflow.CreatedAt); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,$2,'media.created','media',$3,$4,$5)`, uuid.NewV7().String(), actor, item.ID.String(), `{"workflow_created":true}`, item.CreatedAt); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

func (store *Store) ListMedia(ctx context.Context, limit, offset int) ([]catalog.MediaItem, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE deleted_at IS NULL ORDER BY title,id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	items, idStrings, err := scanMediaRows(rows)
	if err != nil {
		return nil, err
	}
	return store.attachMediaDetails(ctx, items, idStrings)
}

// ListMediaByIdentities returns active media items matching any of the given
// verified TMDB or IMDb identity values, in one bounded query. Search and
// review pages use it to mark titles already in the library without paging
// the entire library.
func (store *Store) ListMediaByIdentities(ctx context.Context, tmdbIDs, imdbIDs []string) ([]catalog.MediaItem, error) {
	if tmdbIDs == nil {
		tmdbIDs = []string{}
	}
	if imdbIDs == nil {
		imdbIDs = []string{}
	}
	if len(tmdbIDs) == 0 && len(imdbIDs) == 0 {
		return []catalog.MediaItem{}, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT DISTINCT media.id::text,media.kind,media.title,media.year,media.revision,media.created_at,media.updated_at
		FROM media_items media
		JOIN external_identities identity ON identity.media_id=media.id
		WHERE media.deleted_at IS NULL AND identity.state='verified'
			AND ((identity.namespace='tmdb' AND identity.value=ANY($1::text[])) OR (identity.namespace='imdb' AND identity.value=ANY($2::text[])))
		ORDER BY media.title,media.id::text`, tmdbIDs, imdbIDs)
	if err != nil {
		return nil, err
	}
	items, idStrings, err := scanMediaRows(rows)
	if err != nil {
		return nil, err
	}
	return store.attachMediaDetails(ctx, items, idStrings)
}

// ListMediaByTMDBIDs returns active media items matching any of the given
// verified TMDB identity values.
func (store *Store) ListMediaByTMDBIDs(ctx context.Context, tmdbIDs []string) ([]catalog.MediaItem, error) {
	return store.ListMediaByIdentities(ctx, tmdbIDs, nil)
}

// ListMediaByIMDbIDs returns active media items matching any of the given
// verified IMDb identity values.
func (store *Store) ListMediaByIMDbIDs(ctx context.Context, imdbIDs []string) ([]catalog.MediaItem, error) {
	return store.ListMediaByIdentities(ctx, nil, imdbIDs)
}

// ListAllMediaForStreaming returns every active media item with identities,
// metadata and current playable AltMount file counts in one bulk SQL pass so
// the built-in Stremio/Nuvio addon does not page /api/v1/media over HTTP.
func (store *Store) ListAllMediaForStreaming(ctx context.Context) ([]catalog.MediaItem, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE deleted_at IS NULL ORDER BY title,id`)
	if err != nil {
		return nil, err
	}
	items, idStrings, err := scanMediaRows(rows)
	if err != nil {
		return nil, err
	}
	return store.attachMediaDetails(ctx, items, idStrings)
}

// LookupMediaByIMDb looks up one active media item by kind and verified IMDb id
// directly in PostgreSQL for fast stream-list library checks.
func (store *Store) LookupMediaByIMDb(ctx context.Context, kind catalog.MediaKind, imdb string) (catalog.MediaItem, bool, error) {
	imdb = strings.TrimSpace(imdb)
	if imdb == "" {
		return catalog.MediaItem{}, false, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT media.id::text,media.kind,media.title,media.year,media.revision,media.created_at,media.updated_at
		FROM media_items media
		JOIN external_identities identity ON identity.media_id=media.id
		WHERE media.deleted_at IS NULL AND media.kind=$1 AND identity.namespace='imdb' AND identity.state='verified' AND identity.value=$2
		ORDER BY media.id LIMIT 1`, string(kind), imdb)
	if err != nil {
		return catalog.MediaItem{}, false, err
	}
	items, idStrings, err := scanMediaRows(rows)
	if err != nil || len(items) == 0 {
		return catalog.MediaItem{}, false, err
	}
	detailed, err := store.attachMediaDetails(ctx, items, idStrings)
	if err != nil || len(detailed) == 0 {
		return catalog.MediaItem{}, false, err
	}
	return detailed[0], true, nil
}

func scanMediaRows(rows pgx.Rows) ([]catalog.MediaItem, []string, error) {
	defer rows.Close()
	items := []catalog.MediaItem{}
	idStrings := []string{}
	for rows.Next() {
		var idText string
		var item catalog.MediaItem
		var year *int16
		var revision int64
		if err := rows.Scan(&idText, &item.Kind, &item.Title, &year, &revision, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, nil, err
		}
		var err error
		item.ID, err = uuid.Parse(idText)
		if err != nil {
			return nil, nil, err
		}
		item.Revision = uint64(revision)
		if year != nil {
			converted := uint16(*year)
			item.Year = &converted
		}
		items = append(items, item)
		idStrings = append(idStrings, idText)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	return items, idStrings, nil
}

// attachMediaDetails adds identities, metadata and current playable AltMount
// file counts to items (idStrings in the same order).
func (store *Store) attachMediaDetails(ctx context.Context, items []catalog.MediaItem, idStrings []string) ([]catalog.MediaItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	identitiesByMedia, err := store.identitiesByMediaIDs(ctx, idStrings)
	if err != nil {
		return nil, err
	}
	metadataByMedia, err := store.metadataByMediaIDs(ctx, idStrings)
	if err != nil {
		return nil, err
	}
	playableByMedia, err := store.playableFilesByMediaIDs(ctx, idStrings)
	if err != nil {
		return nil, err
	}
	for index := range items {
		key := items[index].ID.String()
		if ids, ok := identitiesByMedia[key]; ok {
			items[index].Identities = ids
		} else {
			items[index].Identities = []catalog.ExternalIdentity{}
		}
		items[index].Metadata = metadataByMedia[key]
		items[index].PlayableFiles = playableByMedia[key]
	}
	return items, nil
}

func (store *Store) playableFilesByMediaIDs(ctx context.Context, mediaIDs []string) (map[string]int, error) {
	result := make(map[string]int, len(mediaIDs))
	if len(mediaIDs) == 0 {
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT workflow.media_id::text,count(*)::int
		FROM workflows workflow
		JOIN library_link_versions version ON version.workflow_id=workflow.id AND version.state='current'
		WHERE workflow.media_id=ANY($1::uuid[])
		GROUP BY workflow.media_id`, mediaIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID string
		var count int
		if err := rows.Scan(&mediaID, &count); err != nil {
			return nil, err
		}
		result[mediaID] = count
	}
	return result, rows.Err()
}

func (store *Store) identitiesByMediaIDs(ctx context.Context, mediaIDs []string) (map[string][]catalog.ExternalIdentity, error) {
	result := make(map[string][]catalog.ExternalIdentity, len(mediaIDs))
	if len(mediaIDs) == 0 {
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT media_id::text,namespace,value,state,source FROM external_identities WHERE media_id=ANY($1::uuid[]) ORDER BY media_id,namespace,value`, mediaIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID string
		var identity catalog.ExternalIdentity
		if err := rows.Scan(&mediaID, &identity.Namespace, &identity.Value, &identity.State, &identity.Source); err != nil {
			return nil, err
		}
		result[mediaID] = append(result[mediaID], identity)
	}
	return result, rows.Err()
}

func (store *Store) metadataByMediaIDs(ctx context.Context, mediaIDs []string) (map[string]*catalog.MediaMetadata, error) {
	result := make(map[string]*catalog.MediaMetadata, len(mediaIDs))
	if len(mediaIDs) == 0 {
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT media_id::text,data FROM media_metadata WHERE media_id=ANY($1::uuid[])`, mediaIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID string
		var body []byte
		if err := rows.Scan(&mediaID, &body); err != nil {
			return nil, err
		}
		var value catalog.MediaMetadata
		if err := json.Unmarshal(body, &value); err != nil {
			return nil, err
		}
		result[mediaID] = &value
	}
	return result, rows.Err()
}

func (store *Store) identities(ctx context.Context, mediaID uuid.UUID) ([]catalog.ExternalIdentity, error) {
	rows, err := store.Pool.Query(ctx, `SELECT namespace,value,state,source FROM external_identities WHERE media_id=$1 ORDER BY namespace,value`, mediaID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []catalog.ExternalIdentity{}
	for rows.Next() {
		var identity catalog.ExternalIdentity
		if err := rows.Scan(&identity.Namespace, &identity.Value, &identity.State, &identity.Source); err != nil {
			return nil, err
		}
		result = append(result, identity)
	}
	return result, rows.Err()
}

func (store *Store) GetWorkflow(ctx context.Context, id uuid.UUID) (workflows.Workflow, error) {
	var workflow workflows.Workflow
	var idText, mediaText, rootText, profileText string
	var clientText *string
	var selectedText, attemptText *string
	var revision int64
	err := store.Pool.QueryRow(ctx, `SELECT id::text,media_id::text,state,root_id::text,quality_profile_id::text,download_client_id::text,selected_release_id::text,grab_attempt_id::text,revision,created_at,updated_at,COALESCE(attention_code,''),COALESCE(attention_detail,''),EXISTS(SELECT 1 FROM workflow_release_exclusions exclusion WHERE exclusion.workflow_id=workflows.id) FROM workflows WHERE id=$1`, id.String()).Scan(&idText, &mediaText, &workflow.State, &rootText, &profileText, &clientText, &selectedText, &attemptText, &revision, &workflow.CreatedAt, &workflow.UpdatedAt, &workflow.AttentionCode, &workflow.AttentionDetail, &workflow.ReleaseAttemptFailed)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrNotFound
	}
	if err != nil {
		return workflows.Workflow{}, err
	}
	workflow.ID, _ = uuid.Parse(idText)
	workflow.MediaID, _ = uuid.Parse(mediaText)
	workflow.RootID, _ = uuid.Parse(rootText)
	workflow.QualityProfileID, _ = uuid.Parse(profileText)
	if clientText != nil {
		workflow.DownloadClientID, _ = uuid.Parse(*clientText)
	}
	workflow.Revision = uint64(revision)
	if selectedText != nil {
		parsed, parseErr := uuid.Parse(*selectedText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.SelectedRelease = &parsed
	}
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.GrabAttemptID = &parsed
	}
	return workflow, nil
}

func (store *Store) TransitionWorkflow(ctx context.Context, id uuid.UUID, expectedRevision uint64, to workflows.State, reason, actor string, now time.Time) (workflows.Workflow, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return workflows.Workflow{}, err
	}
	defer transaction.Rollback(ctx)
	var workflow workflows.Workflow
	var idText, mediaText, rootText, profileText string
	var clientText *string
	var selectedText, attemptText *string
	var revision int64
	if err := transaction.QueryRow(ctx, `SELECT id::text,media_id::text,state,root_id::text,quality_profile_id::text,download_client_id::text,selected_release_id::text,grab_attempt_id::text,revision,created_at,updated_at FROM workflows WHERE id=$1 FOR UPDATE`, id.String()).Scan(&idText, &mediaText, &workflow.State, &rootText, &profileText, &clientText, &selectedText, &attemptText, &revision, &workflow.CreatedAt, &workflow.UpdatedAt); errors.Is(err, pgx.ErrNoRows) {
		return workflows.Workflow{}, ErrNotFound
	} else if err != nil {
		return workflows.Workflow{}, err
	}
	if uint64(revision) != expectedRevision {
		return workflows.Workflow{}, ErrConcurrentModification
	}
	workflow.ID, _ = uuid.Parse(idText)
	workflow.MediaID, _ = uuid.Parse(mediaText)
	workflow.RootID, _ = uuid.Parse(rootText)
	workflow.QualityProfileID, _ = uuid.Parse(profileText)
	if clientText != nil {
		workflow.DownloadClientID, _ = uuid.Parse(*clientText)
	}
	workflow.Revision = uint64(revision)
	if selectedText != nil {
		parsed, parseErr := uuid.Parse(*selectedText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.SelectedRelease = &parsed
	}
	if attemptText != nil {
		parsed, parseErr := uuid.Parse(*attemptText)
		if parseErr != nil {
			return workflows.Workflow{}, parseErr
		}
		workflow.GrabAttemptID = &parsed
	}
	transition, err := workflow.Transition(to, reason, actor, now)
	if err != nil {
		return workflows.Workflow{}, err
	}
	command, err := transaction.Exec(ctx, `UPDATE workflows SET state=$2,revision=$3,updated_at=$4,terminal_at=CASE WHEN $2 IN ('plex_confirmed','cancelled') THEN $4 ELSE terminal_at END WHERE id=$1 AND revision=$5`, id.String(), workflow.State, int64(workflow.Revision), workflow.UpdatedAt, revision)
	if err != nil {
		return workflows.Workflow{}, err
	}
	if command.RowsAffected() != 1 {
		return workflows.Workflow{}, ErrConcurrentModification
	}
	if workflow.State == workflows.StateCancelled {
		if _, err := transaction.Exec(ctx, `UPDATE acquisition_rounds SET state='cancelled',closed_at=$2,close_reason=$3 WHERE workflow_id=$1 AND state='open'`, id.String(), now.UTC(), reason); err != nil {
			return workflows.Workflow{}, err
		}
		if _, err := transaction.Exec(ctx, `UPDATE workflow_retry_discovery SET state='paused',next_rescan_at=NULL,ready_candidate_id=NULL,ready_first_seen_sequence=NULL,updated_at=$2 WHERE workflow_id=$1`, id.String(), now.UTC()); err != nil {
			return workflows.Workflow{}, err
		}
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO workflow_transitions(workflow_id,to_revision,from_state,to_state,reason,actor,occurred_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, id.String(), int64(workflow.Revision), transition.From, transition.To, transition.Reason, transition.Actor, transition.At); err != nil {
		return workflows.Workflow{}, err
	}
	payload, _ := json.Marshal(map[string]any{"from": transition.From, "to": transition.To})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'workflow',$2,$3,'workflow.transitioned',$4,$5,$5) ON CONFLICT DO NOTHING`, uuid.NewV7().String(), id.String(), int64(workflow.Revision), string(payload), now.UTC()); err != nil {
		return workflows.Workflow{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return workflows.Workflow{}, err
	}
	return workflow, nil
}

func (store *Store) RecordSeerrDelivery(ctx context.Context, instanceID, requestID, eventID string, payload json.RawMessage, now time.Time) (bool, error) {
	digest := sha256.Sum256(payload)
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer transaction.Rollback(ctx)
	deliveryID := uuid.NewV7()
	command, err := transaction.Exec(ctx, `INSERT INTO seerr_deliveries(id,seerr_instance_id,source,event_id,request_id,payload_sha256,payload,received_at) VALUES($1,$2,'webhook',NULLIF($3,''),$4,$5,$6,$7) ON CONFLICT DO NOTHING`, deliveryID.String(), instanceID, eventID, requestID, digest[:], string(payload), now.UTC())
	if err != nil {
		return false, err
	}
	if command.RowsAffected() == 0 {
		if err := transaction.Commit(ctx); err != nil {
			return false, err
		}
		return false, nil
	}
	outboxPayload, _ := json.Marshal(map[string]string{"delivery_id": deliveryID.String(), "request_id": requestID})
	if _, err := transaction.Exec(ctx, `INSERT INTO outbox_events(id,aggregate_type,aggregate_id,aggregate_revision,event_type,payload,occurred_at,available_at) VALUES($1,'seerr_delivery',$2,1,'seerr.reconcile',$3,$4,$4)`, uuid.NewV7().String(), deliveryID.String(), string(outboxPayload), now.UTC()); err != nil {
		return false, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func nullableTime(value time.Time) any { return dbcore.NullableTime(value) }

func (store *Store) Ready(ctx context.Context) error {
	if err := store.Ping(ctx); err != nil {
		return err
	}
	version, err := SchemaVersion(ctx, store.Pool)
	if err != nil {
		return err
	}
	if version != CurrentSchemaVersion {
		return fmt.Errorf("schema version %d, expected %d", version, CurrentSchemaVersion)
	}
	return nil
}
