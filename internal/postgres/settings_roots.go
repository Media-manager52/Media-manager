package postgres

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
)

func (store *Store) CreateLibraryRoot(ctx context.Context, root LibraryRoot) (LibraryRoot, error) {
	if root.ID == (uuid.UUID{}) {
		root.ID = uuid.NewV7()
	}
	root.Edition = strings.TrimSpace(root.Edition)
	if root.Edition == "" {
		root.Edition = EditionStandard
	}
	if !ValidEdition(root.Edition) || root.Edition == Edition4K && root.Default {
		return LibraryRoot{}, errors.New("invalid library root edition: use standard or 4k, and a 4k root cannot be the default")
	}
	plexLibraryID, plexLibraryErr := strconv.ParseInt(strings.TrimSpace(root.PlexLibraryID), 10, 64)
	if root.MediaKind != catalog.KindMovie && root.MediaKind != catalog.KindSeries || strings.TrimSpace(root.Name) == "" || !filepath.IsAbs(root.DestinationRoot) || !filepath.IsAbs(root.PlexVisibleRoot) || !filepath.IsAbs(root.SourceVisibleRoot) || root.PlexInstanceID == nil || plexLibraryErr != nil || plexLibraryID <= 0 {
		return LibraryRoot{}, errors.New("invalid library root")
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return LibraryRoot{}, err
	}
	defer transaction.Rollback(ctx)
	var plexReady bool
	if err := transaction.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM integration_instances WHERE id=$1 AND kind='plex' AND enabled)`, root.PlexInstanceID.String()).Scan(&plexReady); err != nil {
		return LibraryRoot{}, err
	}
	if !plexReady {
		return LibraryRoot{}, errors.New("library root requires an enabled Plex integration")
	}
	if root.Default {
		if _, err := transaction.Exec(ctx, `UPDATE library_roots SET is_default=false WHERE media_kind=$1`, root.MediaKind); err != nil {
			return LibraryRoot{}, err
		}
	}
	plexInstance := root.PlexInstanceID.String()
	root.DestinationRoot = filepath.Clean(root.DestinationRoot)
	root.PlexVisibleRoot = filepath.Clean(root.PlexVisibleRoot)
	root.SourceVisibleRoot = filepath.Clean(root.SourceVisibleRoot)
	root.PlexLibraryID = strings.TrimSpace(root.PlexLibraryID)
	// The edition column is written only for a 4K root; a standard root takes
	// the column default, so the same insert works on schemas before 54.
	insert := `INSERT INTO library_roots(id,media_kind,name,destination_root,plex_visible_root,source_visible_root,plex_instance_id,plex_library_id,is_default,enabled) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9,$10)`
	arguments := []any{root.ID.String(), root.MediaKind, strings.TrimSpace(root.Name), filepath.Clean(root.DestinationRoot), filepath.Clean(root.PlexVisibleRoot), filepath.Clean(root.SourceVisibleRoot), plexInstance, root.PlexLibraryID, root.Default, root.Enabled}
	if root.Edition != EditionStandard {
		insert = `INSERT INTO library_roots(id,media_kind,name,destination_root,plex_visible_root,source_visible_root,plex_instance_id,plex_library_id,is_default,enabled,edition) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9,$10,$11)`
		arguments = append(arguments, root.Edition)
	}
	if _, err := transaction.Exec(ctx, insert, arguments...); err != nil {
		return LibraryRoot{}, err
	}
	return root, transaction.Commit(ctx)
}

func (store *Store) ListLibraryRoots(ctx context.Context) ([]LibraryRoot, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text,media_kind,name,destination_root,plex_visible_root,source_visible_root,plex_instance_id::text,COALESCE(plex_library_id,''),is_default,enabled,edition FROM library_roots ORDER BY media_kind,is_default DESC,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []LibraryRoot{}
	for rows.Next() {
		var root LibraryRoot
		var idText string
		var plexText *string
		if err := rows.Scan(&idText, &root.MediaKind, &root.Name, &root.DestinationRoot, &root.PlexVisibleRoot, &root.SourceVisibleRoot, &plexText, &root.PlexLibraryID, &root.Default, &root.Enabled, &root.Edition); err != nil {
			return nil, err
		}
		root.ID, _ = uuid.Parse(idText)
		if plexText != nil {
			parsed, parseErr := uuid.Parse(*plexText)
			if parseErr != nil {
				return nil, parseErr
			}
			root.PlexInstanceID = &parsed
		}
		result = append(result, root)
	}
	return result, rows.Err()
}
