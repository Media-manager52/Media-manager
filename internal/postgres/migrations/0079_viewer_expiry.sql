-- Guest passes: a personal address may stop working at a set time. NULL keeps
-- the address until the owner removes it, as before.
ALTER TABLE streaming_viewers ADD COLUMN expires_at timestamptz;
