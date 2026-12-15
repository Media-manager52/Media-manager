-- Durable history of Usenet release failures (dead = missing articles, blocked
-- = could not start). stream_release_health is a mutable cache: a later
-- successful prepare overwrites a blocked row with probed, a successful probe
-- deletes a dead row, and expired rows are pruned on load. This append-only
-- table keeps each failure so the owner's 30-day Indexer-ROI still counts it
-- after the cache row has changed or expired.

CREATE TABLE IF NOT EXISTS stream_release_failure_events (
    id bigserial PRIMARY KEY,
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    health_key text NOT NULL CHECK (health_key <> ''),
    status text NOT NULL CHECK (status IN ('blocked', 'dead')),
    indexer_name text NOT NULL DEFAULT '',
    release_title text NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL,
    UNIQUE (profile, health_key, status, recorded_at)
);

CREATE INDEX IF NOT EXISTS stream_release_failure_events_recorded_at_idx
    ON stream_release_failure_events (recorded_at);

-- Backfill the failures that are still in the current health cache so the
-- first Indexer-ROI after the upgrade does not lose them.
INSERT INTO stream_release_failure_events(profile, health_key, status, indexer_name, release_title, recorded_at)
SELECT profile, health_key, status, indexer_name, release_title, recorded_at
FROM stream_release_health
WHERE status IN ('blocked', 'dead')
ON CONFLICT (profile, health_key, status, recorded_at) DO NOTHING;
