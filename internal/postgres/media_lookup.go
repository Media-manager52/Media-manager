package postgres

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

func (store *Store) GetMedia(ctx context.Context, id uuid.UUID) (catalog.MediaItem, error) {
	var item catalog.MediaItem
	var idText string
	var year *int16
	var revision int64
	err := store.Pool.QueryRow(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at FROM media_items WHERE id=$1 AND deleted_at IS NULL`, id.String()).Scan(&idText, &item.Kind, &item.Title, &year, &revision, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return catalog.MediaItem{}, ErrNotFound
	}
	if err != nil {
		return catalog.MediaItem{}, err
	}
	item.ID, _ = uuid.Parse(idText)
	item.Revision = uint64(revision)
	if year != nil {
		converted := uint16(*year)
		item.Year = &converted
	}
	item.Identities, err = store.Identities(ctx, item.ID)
	if err != nil {
		return catalog.MediaItem{}, err
	}
	item.Metadata, err = store.metadata(ctx, item.ID)
	if err != nil {
		return catalog.MediaItem{}, err
	}
	playable, err := store.PlayableFilesByMediaIDs(ctx, []string{item.ID.String()})
	if err != nil {
		return catalog.MediaItem{}, err
	}
	item.PlayableFiles = playable[item.ID.String()]
	return item, nil
}
