package mediastore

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
func (store *MediaLibrary) SearchMedia(ctx context.Context, query string, limit int) ([]catalog.MediaItem, error) {
	return store.SearchMediaKind(ctx, query, "", limit)
}

// SearchMediaKind is SearchMedia narrowed to one media kind when kind is not
// empty. The adoption review searches one kind so a file is never offered a
// title the server would refuse as incompatible.
func (store *MediaLibrary) SearchMediaKind(ctx context.Context, query string, kind catalog.MediaKind, limit int) ([]catalog.MediaItem, error) {
	if limit < 1 || limit > 50 {
		limit = 6
	}
	rows, err := store.Pool.Query(ctx, `SELECT m.id::text,m.title,m.year,COALESCE(md.data->>'original_title',''),COALESCE(md.data->'aliases','[]'::jsonb)
		FROM media_items m LEFT JOIN media_metadata md ON md.media_id=m.id
		WHERE m.deleted_at IS NULL AND ($1 = '' OR m.kind = $1)`, string(kind))
	if err != nil {
		return nil, err
	}
	candidates := []catalog.SearchCandidate{}
	for rows.Next() {
		var idText, title, original string
		var year *int16
		var aliasesJSON []byte
		if err := rows.Scan(&idText, &title, &year, &original, &aliasesJSON); err != nil {
			rows.Close()
			return nil, err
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
		candidate.Names = append(candidate.Names, MetadataAliasNames(aliasesJSON)...)
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	ids := catalog.RankSearch(candidates, query, limit)
	return store.mediaItemsByIDs(ctx, ids)
}

// mediaItemsByIDs loads the full rows for ids in one query, keeping the given
// order, then adds their details in one pass. It avoids a row query per search
// match.
func (store *MediaLibrary) mediaItemsByIDs(ctx context.Context, ids []uuid.UUID) ([]catalog.MediaItem, error) {
	if len(ids) == 0 {
		return []catalog.MediaItem{}, nil
	}
	idStrings := make([]string, len(ids))
	for index, id := range ids {
		idStrings[index] = id.String()
	}
	rows, err := store.Pool.Query(ctx, `SELECT id::text,kind,title,year,revision,created_at,updated_at
		FROM media_items WHERE id=ANY($1::uuid[]) AND deleted_at IS NULL`, idStrings)
	if err != nil {
		return nil, err
	}
	items, _, err := scanMediaRows(rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]catalog.MediaItem, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	ordered := make([]catalog.MediaItem, 0, len(ids))
	orderedIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		item, ok := byID[id]
		if !ok {
			continue
		}
		ordered = append(ordered, item)
		orderedIDs = append(orderedIDs, id.String())
	}
	return store.AttachMediaDetails(ctx, ordered, orderedIDs)
}

// MetadataAliasNames reads the stored alias names from a title's metadata.
func MetadataAliasNames(raw []byte) []string {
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
