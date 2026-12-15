-- A personal link that streams at the same time from two different public
-- IP addresses. This is an owner-only hint, never an automatic block; making
-- a new address clears it.
CREATE TABLE streaming_viewer_sharing_alerts (
    viewer_id uuid PRIMARY KEY,
    viewer text NOT NULL CHECK (char_length(viewer) BETWEEN 1 AND 40),
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    addresses text[] NOT NULL CHECK (cardinality(addresses) BETWEEN 2 AND 16),
    titles text[] NOT NULL DEFAULT '{}' CHECK (cardinality(titles) <= 16),
    first_seen timestamptz NOT NULL,
    last_seen timestamptz NOT NULL
);

CREATE INDEX streaming_viewer_sharing_alerts_last_seen_idx
    ON streaming_viewer_sharing_alerts (last_seen DESC);
