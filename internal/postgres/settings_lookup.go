package postgres

import (
	"context"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

func (store *Store) Integration(ctx context.Context, id uuid.UUID) (Integration, error) {
	return dbcore.LoadIntegration(ctx, store.Pool, id)
}

func allowedIntegration(kind string) bool {
	switch kind {
	case "newznab", "altmount", "plex", "seerr", "tmdb", "mdblist":
		return true
	default:
		return false
	}
}
