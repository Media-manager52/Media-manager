// Package mediastore reads library titles, external identities, metadata and playable file counts.
package mediastore

import "github.com/jackc/pgx/v5/pgxpool"

// MediaLibrary shares the owning store's pool and never closes it.
type MediaLibrary struct{ Pool *pgxpool.Pool }
