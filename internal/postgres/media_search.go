package postgres

import (
	"context"
	"encoding/json"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

// SearchMedia returns up to limit library titles matching query (see
// catalog.RankSearch). Only each title's names are read to match, then the
// matches are loaded in full, so the search field no longer needs the whole
// library in the browser.
func (store *Store) SearchMedia(ctx context.Context, query string, limit int) ([]catalog.MediaItem, error) {
	return store.SearchMediaKind(ctx, query, "", limit)
}

// SearchMediaKind is SearchMedia narrowed to one media kind when kind is not
// empty. The adoption review searches one kind so a file is never offered a
// title the server would refuse as incompatible.
func (store *Store) SearchMediaKind(ctx context.Context, query string, kind catalog.MediaKind, limit int) ([]catalog.MediaItem, error) {
	if limit < 1 || limit > 50 {
		limit = 6
	}
	rows, err := store.Pool.Query(ctx, `SELECT m.id::text,m.kind,m.title,m.year,COALESCE(md.data->>'original_title',''),COALESCE(md.data->'aliases','[]'::jsonb) FROM media_items m LEFT JOIN media_metadata md ON md.media_id=m.id WHERE m.deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	candidates := []catalog.SearchCandidate{}
	for rows.Next() {
		var idText, itemKind, title, original string
		var year *int16
		var aliasesJSON []byte
		if err := rows.Scan(&idText, &itemKind, &title, &year, &original, &aliasesJSON); err != nil {
			rows.Close()
			return nil, err
		}
		if kind != "" && catalog.MediaKind(itemKind) != kind {
			continue
		}
		id, err := uuid.Parse(idText)
		if err != nil {
			continue
		}
		candidate := catalog.SearchCandidate{ID: id, Title: title}
		if year != nil {
			converted := uint16(*year)
			candidate.Year = &converted
		}
		if original != "" {
			candidate.Names = append(candidate.Names, original)
		}
		candidate.Names = append(candidate.Names, metadataAliasNames(aliasesJSON)...)
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	ids := catalog.RankSearch(candidates, query, limit)
	items := make([]catalog.MediaItem, 0, len(ids))
	idStrings := make([]string, 0, len(ids))
	for _, id := range ids {
		item, err := store.mediaRow(ctx, id)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		idStrings = append(idStrings, id.String())
	}
	return store.attachMediaDetails(ctx, items, idStrings)
}

// metadataAliasNames reads the stored alias names from a title's metadata.
func metadataAliasNames(raw []byte) []string {
	var aliases []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &aliases) != nil {
		return nil
	}
	names := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		if alias.Name != "" {
			names = append(names, alias.Name)
		}
	}
	return names
}

// mediaRow reads one title's own row.
func (store *Store) mediaRow(ctx context.Context, id uuid.UUID) (catalog.MediaItem, error) {
	item := catalog.MediaItem{ID: id}
	var year *int16
	var revision int64
	if err := store.Pool.QueryRow(ctx, `SELECT kind,title,year,revision,created_at,updated_at FROM media_items WHERE id=$1`, id.String()).Scan(&item.Kind, &item.Title, &year, &revision, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return catalog.MediaItem{}, err
	}
	item.Revision = uint64(revision)
	if year != nil {
		converted := uint16(*year)
		item.Year = &converted
	}
	return item, nil
}
