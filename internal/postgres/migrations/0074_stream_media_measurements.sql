-- Measured media facts of streaming uploads. A row belongs to one exact
-- indexer upload (integration + the indexer's own release id): it is written
-- after AltMount prepared that upload and ffprobe read its tracks, so stream
-- lists can state the real spoken and subtitle languages of that upload only.

CREATE TABLE IF NOT EXISTS stream_media_measurements (
    integration_id uuid NOT NULL REFERENCES integration_instances(id) ON DELETE CASCADE,
    native_guid text NOT NULL CHECK (native_guid <> ''),
    title text NOT NULL,
    nzb_sha256 bytea NOT NULL CHECK (octet_length(nzb_sha256) = 32),
    file_size bigint NOT NULL CHECK (file_size >= 0),
    outcome text NOT NULL CHECK (outcome IN ('measured', 'unreadable')),
    media jsonb NOT NULL CHECK (jsonb_typeof(media) = 'object'),
    measured_at timestamptz NOT NULL,
    PRIMARY KEY (integration_id, native_guid)
);

CREATE INDEX IF NOT EXISTS stream_media_measurements_measured_at_idx
    ON stream_media_measurements (measured_at);
