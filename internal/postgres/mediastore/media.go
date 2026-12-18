package mediastore

import (
	"context"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
)

func (store *MediaLibrary) ListMedia(ctx context.Context, limit, offset int) ([]catalog.MediaItem, error) {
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
	return store.AttachMediaDetails(ctx, items, idStrings)
}

// ListMediaByIdentities returns active media items matching any of the given
// verified TMDB or IMDb identity values, in one bounded query. Search and
// review pages use it to mark titles already in the library without paging
// the entire library.
func (store *MediaLibrary) ListMediaByIdentities(ctx context.Context, tmdbIDs, imdbIDs []string) ([]catalog.MediaItem, error) {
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
	return store.AttachMediaDetails(ctx, items, idStrings)
}

// ListMediaByTMDBIDs returns active media items matching any of the given
// verified TMDB identity values.
func (store *MediaLibrary) ListMediaByTMDBIDs(ctx context.Context, tmdbIDs []string) ([]catalog.MediaItem, error) {
	return store.ListMediaByIdentities(ctx, tmdbIDs, nil)
}

// ListMediaByIMDbIDs returns active media items matching any of the given
// verified IMDb identity values.
func (store *MediaLibrary) ListMediaByIMDbIDs(ctx context.Context, imdbIDs []string) ([]catalog.MediaItem, error) {
	return store.ListMediaByIdentities(ctx, nil, imdbIDs)
}

// ListAllMediaForStreaming returns every active media item with identities,
// metadata and current playable AltMount file counts in one bulk SQL pass so
// the built-in Stremio/Nuvio addon does not page /api/v1/media over HTTP.
func (store *MediaLibrary) ListAllMediaForStreaming(ctx context.Context) ([]catalog.MediaItem, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE deleted_at IS NULL ORDER BY title,id`)
	if err != nil {
		return nil, err
	}
	items, idStrings, err := scanMediaRows(rows)
	if err != nil {
		return nil, err
	}
	return store.AttachMediaDetails(ctx, items, idStrings)
}

// LookupMediaByIMDb looks up one active media item by kind and verified IMDb id
// directly in PostgreSQL for fast stream-list library checks.
func (store *MediaLibrary) LookupMediaByIMDb(ctx context.Context, kind catalog.MediaKind, imdb string) (catalog.MediaItem, bool, error) {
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
	detailed, err := store.AttachMediaDetails(ctx, items, idStrings)
	if err != nil || len(detailed) == 0 {
		return catalog.MediaItem{}, false, err
	}
	return detailed[0], true, nil
}
