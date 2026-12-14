-- Problem reports a person sends from their own page (Min side). Telemetry
-- is copied from the server's own playback record, never from the browser.
CREATE TABLE support_tickets (
    id uuid PRIMARY KEY,
    viewer_id uuid,
    viewer text NOT NULL,
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    session_id text NOT NULL DEFAULT '',
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    imdb_id text NOT NULL DEFAULT '',
    kind text NOT NULL DEFAULT '',
    season integer NOT NULL DEFAULT 0,
    episode integer NOT NULL DEFAULT 0,
    category text NOT NULL CHECK (category IN ('danish_audio', 'danish_subtitles', 'stutters', 'wrong_title', 'poor_quality', 'other')),
    message text NOT NULL DEFAULT '' CHECK (length(message) <= 500),
    telemetry jsonb NOT NULL DEFAULT '{}'::jsonb,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    reply text NOT NULL DEFAULT '' CHECK (length(reply) <= 500),
    created_at timestamptz NOT NULL,
    resolved_at timestamptz
);
CREATE INDEX support_tickets_status_created_idx ON support_tickets (status, created_at DESC);
CREATE INDEX support_tickets_viewer_created_idx ON support_tickets (viewer_id, created_at DESC) WHERE viewer_id IS NOT NULL;
