// Package runtimestore reads and writes runtime settings as JSON.
package runtimestore

import "github.com/jackc/pgx/v5/pgxpool"

// RuntimeSettings shares the owning store's pool and never closes it.
type RuntimeSettings struct{ Pool *pgxpool.Pool }
