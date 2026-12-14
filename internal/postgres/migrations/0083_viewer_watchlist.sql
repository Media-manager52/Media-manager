-- Min liste: titles a person saved on their own page; shown as a personal
-- row in their own Nuvio/Stremio address.
CREATE TABLE viewer_watchlist (
    viewer_id uuid NOT NULL,
    imdb_id text NOT NULL CHECK (imdb_id ~ '^tt[0-9]{1,12}$'),
    kind text NOT NULL CHECK (kind IN ('movie', 'series')),
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    poster text NOT NULL DEFAULT '' CHECK (length(poster) <= 1000),
    year integer NOT NULL DEFAULT 0,
    added_at timestamptz NOT NULL,
    PRIMARY KEY (viewer_id, imdb_id)
);
CREATE INDEX viewer_watchlist_viewer_added_idx ON viewer_watchlist (viewer_id, added_at DESC);
