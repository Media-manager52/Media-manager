// Package measurementstore keeps track measurements for one specific upload and episode.
package measurementstore

import "github.com/jackc/pgx/v5/pgxpool"

// Measurements shares the owning store's pool and never closes it.
type Measurements struct{ Pool *pgxpool.Pool }
