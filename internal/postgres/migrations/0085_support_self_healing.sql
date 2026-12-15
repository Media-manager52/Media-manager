-- Self-healing problem reports: title-scoped release bans, title-scoped
-- failed releases, automatic actions on tickets, and the two new report
-- categories.

ALTER TABLE support_tickets
    ADD COLUMN IF NOT EXISTS actions jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE support_tickets DROP CONSTRAINT IF EXISTS support_tickets_category_check;
ALTER TABLE support_tickets ADD CONSTRAINT support_tickets_category_check
    CHECK (category IN ('danish_audio', 'danish_subtitles', 'stutters', 'wrong_title', 'poor_quality', 'wrong_language', 'wont_start', 'other'));

-- Existing owner bans stay global: scope_kind and scope_imdb are empty and
-- release_key equals the normalized release name stored in title_key. A
-- title-scoped ban has a distinct title_key (release + title scope) and
-- matches only that media title.
ALTER TABLE streaming_release_bans
    ADD COLUMN IF NOT EXISTS release_key text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS scope_kind text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS scope_imdb text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS scope_title text NOT NULL DEFAULT '';

UPDATE streaming_release_bans SET release_key = title_key WHERE release_key = '';

ALTER TABLE streaming_release_bans DROP CONSTRAINT IF EXISTS streaming_release_bans_title_key_check;
ALTER TABLE streaming_release_bans ADD CONSTRAINT streaming_release_bans_title_key_check
    CHECK (length(title_key) BETWEEN 1 AND 600);

-- A release that did not start is skipped for one media title for a week.
-- Unlike a release ban it expires, and the owner can lift it sooner.
CREATE TABLE IF NOT EXISTS streaming_release_failures (
    scope_key text NOT NULL CHECK (length(scope_key) BETWEEN 1 AND 200),
    release_key text NOT NULL CHECK (length(release_key) BETWEEN 1 AND 600),
    release_title text NOT NULL CHECK (length(release_title) BETWEEN 1 AND 500),
    scope_kind text NOT NULL DEFAULT '',
    scope_imdb text NOT NULL DEFAULT '',
    scope_title text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '' CHECK (length(reason) <= 200),
    recorded_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (scope_key, release_key)
);

CREATE INDEX IF NOT EXISTS streaming_release_failures_expires_idx
    ON streaming_release_failures (expires_at);
