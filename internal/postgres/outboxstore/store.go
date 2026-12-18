// Package outboxstore owns queue claims, leases, timing, retention and Seerr delivery jobs.
package outboxstore

import "github.com/jackc/pgx/v5/pgxpool"

// Outbox shares the owning store's pool and never closes it.
type Outbox struct{ Pool *pgxpool.Pool }
