package streamingstore

import (
	"context"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// CatalogVersion is one saved earlier version of a profile's catalog settings.
type CatalogVersion struct {
	ID         uuid.UUID
	Profile    string
	Definition []byte
	Note       string
	CreatedAt  time.Time
}

// ErrCatalogVersionNotFound is returned for an unknown version id.
var ErrCatalogVersionNotFound = errors.New("no catalog version with that id")

// catalogVersionsKept is how many earlier versions are kept per profile.
const catalogVersionsKept = 50

// SaveCatalogVersion keeps definition as an earlier version and prunes the
// oldest beyond catalogVersionsKept.
func (store *Streaming) SaveCatalogVersion(ctx context.Context, profile string, definition []byte, note string, now time.Time) (CatalogVersion, error) {
	version := CatalogVersion{ID: uuid.NewV7(), Profile: normalizeHealthProfile(profile), Definition: definition, Note: strings.TrimSpace(note), CreatedAt: now.UTC()}
	if len([]rune(version.Note)) > 200 {
		version.Note = string([]rune(version.Note)[:200])
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return CatalogVersion{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO catalog_versions(id, profile, definition, note, created_at) VALUES($1,$2,$3,$4,$5)`,
		version.ID.String(), version.Profile, definition, version.Note, version.CreatedAt); err != nil {
		return CatalogVersion{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM catalog_versions WHERE profile=$1 AND id NOT IN (
		SELECT id FROM catalog_versions WHERE profile=$1 ORDER BY created_at DESC LIMIT $2)`, version.Profile, catalogVersionsKept); err != nil {
		return CatalogVersion{}, err
	}
	return version, tx.Commit(ctx)
}

// ListCatalogVersions returns a profile's earlier versions, newest first,
// without their definitions.
func (store *Streaming) ListCatalogVersions(ctx context.Context, profile string) ([]CatalogVersion, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text, profile, note, created_at FROM catalog_versions WHERE profile=$1 ORDER BY created_at DESC`, normalizeHealthProfile(profile))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := []CatalogVersion{}
	for rows.Next() {
		var version CatalogVersion
		var id string
		if err := rows.Scan(&id, &version.Profile, &version.Note, &version.CreatedAt); err != nil {
			return nil, err
		}
		if version.ID, err = uuid.Parse(id); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

// CatalogVersionDefinition returns one earlier version's settings.
func (store *Streaming) CatalogVersionDefinition(ctx context.Context, profile string, id uuid.UUID) ([]byte, error) {
	var definition []byte
	err := store.Pool.QueryRow(ctx, `SELECT definition FROM catalog_versions WHERE id=$1 AND profile=$2`, id.String(), normalizeHealthProfile(profile)).Scan(&definition)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCatalogVersionNotFound
	}
	return definition, err
}
