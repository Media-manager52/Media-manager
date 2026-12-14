-- Personal Stremio/Nuvio viewers and addon-wide link settings, moved out of
-- viewers.json into PostgreSQL so S17 restore-verified backups cover them and
-- token authentication runs in O(1) via SHA-256 hash lookup.
-- Raw viewer tokens are AES-256-GCM sealed with the server key using
-- purpose-bound AAD; plaintext tokens never live in the database.

CREATE TABLE IF NOT EXISTS streaming_viewers (
    id uuid PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    profile text NOT NULL CHECK (profile IN ('main', 'kids')),
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    token_ciphertext bytea NOT NULL CHECK (octet_length(token_ciphertext) BETWEEN 29 AND 4096),
    dolby_vision text NOT NULL DEFAULT '' CHECK (dolby_vision IN ('', 'yes', 'no')),
    device text NOT NULL DEFAULT '' CHECK (device IN ('', '4k', 'hd', 'mobile')),
    max_concurrent_streams integer NOT NULL DEFAULT 0 CHECK (max_concurrent_streams BETWEEN 0 AND 20),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS streaming_viewers_name_lower_uidx
    ON streaming_viewers (lower(name));

CREATE TABLE IF NOT EXISTS streaming_addon_settings (
    singleton boolean PRIMARY KEY CHECK (singleton),
    shared_links_disabled boolean NOT NULL DEFAULT false,
    imported_legacy_viewers_at timestamptz,
    updated_at timestamptz NOT NULL
);
