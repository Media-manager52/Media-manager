package accountstore

import "github.com/jackc/pgx/v5/pgxpool"

// Accounts holds the SQL for streaming viewers and addon access settings.
// postgres.Store embeds it so callers keep using the one store.
type Accounts struct{ Pool *pgxpool.Pool }
