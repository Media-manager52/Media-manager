package mediastore

import (
	"context"
	"encoding/json"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/media-manager/media-manager/internal/catalog"
)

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
func (store *MediaLibrary) AttachMediaDetails(ctx context.Context, items []catalog.MediaItem, idStrings []string) ([]catalog.MediaItem, error) {
	if len(items) == 0 {
		return items, nil
	}
	identitiesByMedia, err := store.IdentitiesByMediaIDs(ctx, idStrings)
	if err != nil {
		return nil, err
	}
	metadataByMedia, err := store.metadataByMediaIDs(ctx, idStrings)
	if err != nil {
		return nil, err
	}
	playableByMedia, err := store.PlayableFilesByMediaIDs(ctx, idStrings)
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

func (store *MediaLibrary) PlayableFilesByMediaIDs(ctx context.Context, mediaIDs []string) (map[string]int, error) {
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

func (store *MediaLibrary) IdentitiesByMediaIDs(ctx context.Context, mediaIDs []string) (map[string][]catalog.ExternalIdentity, error) {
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

func (store *MediaLibrary) metadataByMediaIDs(ctx context.Context, mediaIDs []string) (map[string]*catalog.MediaMetadata, error) {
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

func (store *MediaLibrary) Identities(ctx context.Context, mediaID uuid.UUID) ([]catalog.ExternalIdentity, error) {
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
