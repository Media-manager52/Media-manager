package importliststore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/importlists"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

// MDBListSyncInterval is how often a followed list is read again, like
// Sonarr's list sync. One read is one request to mdblist.com; it never
// searches an indexer by itself.
const MDBListSyncInterval = 6 * time.Hour

// MDBListSettings is what the owner chooses for a followed list. Empty
// roots and profiles mean the defaults of each media kind.
type MDBListSettings struct {
	Name                   string
	Owner                  string
	Slug                   string
	Enabled                bool
	MovieRootID            *uuid.UUID
	MovieQualityProfileID  *uuid.UUID
	SeriesRootID           *uuid.UUID
	SeriesQualityProfileID *uuid.UUID
}

// ImportListEntry is one title a followed list has carried.
type ImportListEntry struct {
	MediaKind   string     `json:"media_kind"`
	TMDBID      int64      `json:"tmdb_id"`
	IMDbID      string     `json:"imdb_id,omitempty"`
	TVDBID      int64      `json:"tvdb_id,omitempty"`
	Title       string     `json:"title"`
	Year        int        `json:"year,omitempty"`
	Rank        int        `json:"rank"`
	State       string     `json:"state"`
	Detail      string     `json:"detail,omitempty"`
	MediaID     *uuid.UUID `json:"media_id,omitempty"`
	Attempts    int        `json:"attempts"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func invalidList(message string) error {
	return dbcore.Refuse("invalid_import_list", message, "Check the list address, the library folders and the quality profiles.")
}

// validateTargets checks the chosen folders and profiles belong to the right
// media kind and are enabled, and fills their names.
func validateTargets(ctx context.Context, transaction pgx.Tx, item *ImportList) error {
	checks := []struct {
		id    *uuid.UUID
		query string
		kind  string
		name  *string
		what  string
	}{
		{item.MovieRootID, `SELECT name FROM library_roots WHERE id=$1 AND media_kind=$2 AND enabled`, "movie", &item.MovieRootName, "the film library folder is not available"},
		{item.MovieQualityProfileID, `SELECT name FROM quality_profiles WHERE id=$1 AND media_kind=$2 AND enabled`, "movie", &item.MovieQualityProfile, "the film quality profile is not available"},
		{item.SeriesRootID, `SELECT name FROM library_roots WHERE id=$1 AND media_kind=$2 AND enabled`, "series", &item.SeriesRootName, "the series library folder is not available"},
		{item.SeriesQualityProfileID, `SELECT name FROM quality_profiles WHERE id=$1 AND media_kind=$2 AND enabled`, "series", &item.SeriesQualityProfile, "the series quality profile is not available"},
	}
	for _, check := range checks {
		if check.id == nil {
			continue
		}
		if err := transaction.QueryRow(ctx, check.query, check.id.String(), check.kind).Scan(check.name); errors.Is(err, pgx.ErrNoRows) {
			return invalidList(check.what)
		} else if err != nil {
			return err
		}
	}
	return nil
}

func normalizeMDBListSettings(settings MDBListSettings) (MDBListSettings, error) {
	settings.Name = strings.TrimSpace(settings.Name)
	settings.Owner, settings.Slug = strings.TrimSpace(settings.Owner), strings.TrimSpace(settings.Slug)
	if settings.Name == "" {
		settings.Name = settings.Slug
	}
	if len(settings.Name) > 200 {
		return settings, invalidList("the name must be at most 200 characters")
	}
	if !(importlists.MDBListRef{Owner: settings.Owner, Slug: settings.Slug}).Valid() {
		return settings, invalidList("the MDBList list address is invalid")
	}
	return settings, nil
}

// CreateMDBList follows a public MDBList list. Its first read is due at once.
func (store *ImportLists) CreateMDBList(ctx context.Context, settings MDBListSettings, now time.Time) (ImportList, error) {
	settings, err := normalizeMDBListSettings(settings)
	if err != nil {
		return ImportList{}, err
	}
	item := ImportList{ID: uuid.NewV7(), Name: settings.Name, Provider: "mdblist", Enabled: settings.Enabled, SourceOwner: settings.Owner, SourceSlug: settings.Slug,
		MovieRootID: settings.MovieRootID, MovieQualityProfileID: settings.MovieQualityProfileID, SeriesRootID: settings.SeriesRootID, SeriesQualityProfileID: settings.SeriesQualityProfileID,
		CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return ImportList{}, err
	}
	defer transaction.Rollback(ctx)
	if err := validateTargets(ctx, transaction, &item); err != nil {
		return ImportList{}, err
	}
	var duplicate string
	if err := transaction.QueryRow(ctx, `SELECT name FROM import_lists WHERE lower(name)=lower($1) OR (provider='mdblist' AND lower(source_owner)=lower($2) AND lower(source_slug)=lower($3)) LIMIT 1`, item.Name, item.SourceOwner, item.SourceSlug).Scan(&duplicate); err == nil {
		return ImportList{}, dbcore.Refuse("import_list_exists", "a list with this name or address is already followed", "Open the list "+duplicate+" instead.")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ImportList{}, err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO import_lists(id,name,provider,enabled,movie_root_id,movie_quality_profile_id,series_root_id,series_quality_profile_id,source_owner,source_slug,next_sync_at,created_at,updated_at) VALUES($1,$2,'mdblist',$3,$4,$5,$6,$7,$8,$9,$10,$10,$10)`,
		item.ID.String(), item.Name, item.Enabled, optionalUUID(item.MovieRootID), optionalUUID(item.MovieQualityProfileID), optionalUUID(item.SeriesRootID), optionalUUID(item.SeriesQualityProfileID), item.SourceOwner, item.SourceSlug, now.UTC()); err != nil {
		return ImportList{}, err
	}
	next := now.UTC()
	item.NextSyncAt = &next
	item.Entries = &ImportListCounts{}
	item.SourceURL = importlists.MDBListRef{Owner: item.SourceOwner, Slug: item.SourceSlug}.URL()
	detail, _ := json.Marshal(map[string]any{"name": item.Name, "provider": "mdblist", "source": item.SourceURL, "enabled": item.Enabled})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','import_list.created','import_list',$2,$3,$4)`, uuid.NewV7().String(), item.ID.String(), detail, now.UTC()); err != nil {
		return ImportList{}, err
	}
	return item, transaction.Commit(ctx)
}

// UpdateMDBList changes a followed list's name, folders, profiles and
// whether it is followed. The list address stays. Titles already added keep
// their folder and profile; the new choice applies to titles added later.
// Turning a list back on makes its next read due at once.
func (store *ImportLists) UpdateMDBList(ctx context.Context, id uuid.UUID, settings MDBListSettings, now time.Time) (ImportList, error) {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return ImportList{}, err
	}
	defer transaction.Rollback(ctx)
	var provider, owner, slug string
	var wasEnabled bool
	if err := transaction.QueryRow(ctx, `SELECT provider,COALESCE(source_owner,''),COALESCE(source_slug,''),enabled FROM import_lists WHERE id=$1 FOR UPDATE`, id.String()).Scan(&provider, &owner, &slug, &wasEnabled); errors.Is(err, pgx.ErrNoRows) {
		return ImportList{}, dbcore.ErrNotFound
	} else if err != nil {
		return ImportList{}, err
	}
	if provider != "mdblist" {
		return ImportList{}, invalidList("only MDBList lists can be changed here")
	}
	settings.Owner, settings.Slug = owner, slug
	settings, err = normalizeMDBListSettings(settings)
	if err != nil {
		return ImportList{}, err
	}
	item := ImportList{ID: id, Name: settings.Name, MovieRootID: settings.MovieRootID, MovieQualityProfileID: settings.MovieQualityProfileID, SeriesRootID: settings.SeriesRootID, SeriesQualityProfileID: settings.SeriesQualityProfileID}
	if err := validateTargets(ctx, transaction, &item); err != nil {
		return ImportList{}, err
	}
	var duplicate string
	if err := transaction.QueryRow(ctx, `SELECT name FROM import_lists WHERE lower(name)=lower($1) AND id<>$2 LIMIT 1`, item.Name, id.String()).Scan(&duplicate); err == nil {
		return ImportList{}, dbcore.Refuse("import_list_exists", "another list already has this name", "Choose another name.")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ImportList{}, err
	}
	if _, err := transaction.Exec(ctx, `UPDATE import_lists SET name=$2,enabled=$3,movie_root_id=$4,movie_quality_profile_id=$5,series_root_id=$6,series_quality_profile_id=$7,
		next_sync_at=CASE WHEN $3 AND NOT $8 THEN $9 ELSE next_sync_at END,updated_at=$9 WHERE id=$1`,
		id.String(), item.Name, settings.Enabled, optionalUUID(item.MovieRootID), optionalUUID(item.MovieQualityProfileID), optionalUUID(item.SeriesRootID), optionalUUID(item.SeriesQualityProfileID), wasEnabled, now.UTC()); err != nil {
		return ImportList{}, err
	}
	detail, _ := json.Marshal(map[string]any{"name": item.Name, "enabled": settings.Enabled})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','import_list.updated','import_list',$2,$3,$4)`, uuid.NewV7().String(), id.String(), detail, now.UTC()); err != nil {
		return ImportList{}, err
	}
	if err := transaction.Commit(ctx); err != nil {
		return ImportList{}, err
	}
	return store.ImportList(ctx, id)
}

// DeleteImportList stops following a list and forgets its titles. Titles it
// added stay in the library exactly as they are. Lists with reviewed IMDb
// snapshots are kept, as their snapshots are history.
func (store *ImportLists) DeleteImportList(ctx context.Context, id uuid.UUID, now time.Time) error {
	transaction, err := store.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	var name string
	if err := transaction.QueryRow(ctx, `SELECT name FROM import_lists WHERE id=$1 FOR UPDATE`, id.String()).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
		return dbcore.ErrNotFound
	} else if err != nil {
		return err
	}
	var snapshots bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM import_list_snapshots WHERE import_list_id=$1)`, id.String()).Scan(&snapshots); err != nil {
		return err
	}
	if snapshots {
		return dbcore.Refuse("import_list_has_history", "this list has reviewed snapshots and cannot be deleted", "Turn the list off instead.")
	}
	// A sync still waiting in the queue finds no list and does nothing.
	if _, err := transaction.Exec(ctx, `DELETE FROM import_lists WHERE id=$1`, id.String()); err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]any{"name": name})
	if _, err := transaction.Exec(ctx, `INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at) VALUES($1,'owner','import_list.deleted','import_list',$2,$3,$4)`, uuid.NewV7().String(), id.String(), detail, now.UTC()); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}
