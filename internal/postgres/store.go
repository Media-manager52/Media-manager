package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

var (
	ErrConcurrentModification      = dbcore.ErrConcurrentModification
	ErrNotFound                    = dbcore.ErrNotFound
	ErrInvalidQualityProfilePolicy = errors.New("invalid quality profile policy")
)

const (
	defaultDBMaxConns int32 = 12
	minDBMaxConns     int32 = 2
	maxDBMaxConns     int32 = 100
)

// resolveMaxConns picks the pool limit: DB_MAX_CONNS (2..100) when valid,
// else a pool_max_conns explicitly set in databaseURL, else 12.
func resolveMaxConns(envValue, databaseURL string, parsed int32) int32 {
	if value, err := strconv.Atoi(strings.TrimSpace(envValue)); err == nil && value >= int(minDBMaxConns) && value <= int(maxDBMaxConns) {
		return int32(value)
	}
	if strings.Contains(databaseURL, "pool_max_conns") && parsed >= minDBMaxConns && parsed <= maxDBMaxConns {
		return parsed
	}
	return defaultDBMaxConns
}

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	config.MaxConns = resolveMaxConns(os.Getenv("DB_MAX_CONNS"), databaseURL, config.MaxConns)
	config.MinConns = 1
	config.MaxConnLifetime = 30 * time.Minute
	// The owner read models are wide queries over few rows. PostgreSQL's cost
	// estimate for them crosses the JIT threshold, and compiling then takes
	// seconds while running takes milliseconds. A database URL that sets jit
	// itself keeps its choice.
	if _, set := config.ConnConfig.RuntimeParams["jit"]; !set {
		config.ConnConfig.RuntimeParams["jit"] = "off"
	}
	// Many read models filter with optional parameters ("$3 IS NULL OR
	// workflow.media_id=$3"). After a prepared statement has run a few times
	// PostgreSQL may switch to a generic plan that cannot prune those branches;
	// for the workflow list that plan took a minute instead of milliseconds and
	// ran into the HTTP write timeout. Planning for the actual values costs a
	// few milliseconds. A database URL that sets plan_cache_mode keeps its
	// choice.
	if _, set := config.ConnConfig.RuntimeParams["plan_cache_mode"]; !set {
		config.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_custom_plan"
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return newStore(pool), nil
}

func (store *Store) Close()                         { store.Pool.Close() }
func (store *Store) Ping(ctx context.Context) error { return store.Pool.Ping(ctx) }

func nullableTime(value time.Time) any { return dbcore.NullableTime(value) }

func (store *Store) Ready(ctx context.Context) error {
	if err := store.Ping(ctx); err != nil {
		return err
	}
	version, err := SchemaVersion(ctx, store.Pool)
	if err != nil {
		return err
	}
	if version != CurrentSchemaVersion {
		return fmt.Errorf("schema version %d, expected %d", version, CurrentSchemaVersion)
	}
	return nil
}
