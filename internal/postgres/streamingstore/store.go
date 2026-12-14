package streamingstore

import "github.com/jackc/pgx/v5/pgxpool"

// Streaming holds the SQL for durable Stremio/Nuvio playback history and
// Usenet release health. postgres.Store embeds it so callers keep using the
// one store.
type Streaming struct{ Pool *pgxpool.Pool }
