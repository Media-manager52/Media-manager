-- Owner settings changed from the website instead of .env files, such as
-- which parts of Media Manager are shown ("modules").
CREATE TABLE runtime_settings (
    key text PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9_.]{0,62}$'),
    value jsonb NOT NULL,
    updated_at timestamptz NOT NULL
);
