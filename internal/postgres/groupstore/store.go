// Package groupstore summarizes verified Danish audio and subtitle evidence by release group.
package groupstore

import "github.com/jackc/pgx/v5/pgxpool"

// GroupHistory shares the owning store's pool and never closes it.
type GroupHistory struct{ Pool *pgxpool.Pool }
