-- Earlier versions of the curated catalog settings, saved each time the
-- owner changes them in Katalogstudie, so any version can be restored.
CREATE TABLE catalog_versions (
    id uuid PRIMARY KEY,
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    definition jsonb NOT NULL,
    note text NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_at timestamptz NOT NULL
);
CREATE INDEX catalog_versions_profile_created_idx ON catalog_versions (profile, created_at DESC);
