-- Durable Stremio/Nuvio playback history (including Stream Doctor telemetry:
-- indexer, TTFB, peak bitrate, failure code) and per-profile Usenet release
-- health (blocked / dead / probed), moved out of JSON files into PostgreSQL so
-- S17 restore-verified backups cover them and zero disk I/O runs under hot
-- playback mutexes.

CREATE TABLE IF NOT EXISTS streaming_playback_history (
    id uuid PRIMARY KEY,
    session_key text NOT NULL,
    viewer text NOT NULL DEFAULT '',
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    kind text NOT NULL DEFAULT '',
    title text NOT NULL DEFAULT '',
    year integer NOT NULL DEFAULT 0,
    season integer NOT NULL DEFAULT 0,
    episode integer NOT NULL DEFAULT 0,
    imdb_id text NOT NULL DEFAULT '',
    poster text NOT NULL DEFAULT '',
    release_title text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT '',
    indexer_name text NOT NULL DEFAULT '',
    quality text NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    position_bytes bigint NOT NULL DEFAULT 0 CHECK (position_bytes >= 0),
    duration_seconds double precision NOT NULL DEFAULT 0 CHECK (duration_seconds >= 0),
    bytes_sent bigint NOT NULL DEFAULT 0 CHECK (bytes_sent >= 0),
    peak_bps bigint NOT NULL DEFAULT 0 CHECK (peak_bps >= 0),
    ttfb_ms integer CHECK (ttfb_ms IS NULL OR ttfb_ms >= 0),
    state text NOT NULL DEFAULT 'stopped',
    failure_code text NOT NULL DEFAULT '',
    device text NOT NULL DEFAULT '',
    address text NOT NULL DEFAULT '',
    started_at timestamptz NOT NULL,
    last_activity timestamptz NOT NULL,
    ended_at timestamptz
);

CREATE INDEX IF NOT EXISTS streaming_playback_history_started_at_idx
    ON streaming_playback_history (started_at DESC);

CREATE INDEX IF NOT EXISTS streaming_playback_history_viewer_started_idx
    ON streaming_playback_history (lower(viewer), started_at DESC);

CREATE INDEX IF NOT EXISTS streaming_playback_history_imdb_started_idx
    ON streaming_playback_history (imdb_id, started_at DESC)
    WHERE imdb_id <> '';

CREATE TABLE IF NOT EXISTS stream_release_health (
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    health_key text NOT NULL CHECK (health_key <> ''),
    status text NOT NULL CHECK (status IN ('blocked', 'dead', 'probed')),
    indexer_name text NOT NULL DEFAULT '',
    release_title text NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (profile, health_key)
);

CREATE INDEX IF NOT EXISTS stream_release_health_expires_at_idx
    ON stream_release_health (expires_at);

CREATE TABLE IF NOT EXISTS streaming_legacy_imports (
    import_key text PRIMARY KEY CHECK (import_key <> ''),
    imported_count integer NOT NULL DEFAULT 0 CHECK (imported_count >= 0),
    imported_at timestamptz NOT NULL
);
