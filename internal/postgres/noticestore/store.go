package noticestore

import "github.com/jackc/pgx/v5/pgxpool"

// Notices holds this subject's SQL. postgres.Store embeds it, so callers keep
// using the one store.
type Notices struct{ Pool *pgxpool.Pool }
