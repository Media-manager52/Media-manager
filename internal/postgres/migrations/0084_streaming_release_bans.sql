-- Releases the owner banned from Nuvio/Stremio, usually from a problem report
-- (wrong language, wrong title). Matched by normalized release name, for
-- every profile and indexer, until removed.
CREATE TABLE streaming_release_bans (
    title_key text PRIMARY KEY CHECK (length(title_key) BETWEEN 1 AND 300),
    release_title text NOT NULL CHECK (length(release_title) BETWEEN 1 AND 500),
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 200),
    created_at timestamptz NOT NULL
);
