-- Each person's own language preference on Min side. Existing viewers keep
-- NULL, which behaves like "Ingen krav".
ALTER TABLE streaming_viewers ADD COLUMN language text;
ALTER TABLE streaming_viewers
    ADD CONSTRAINT streaming_viewers_language_check
    CHECK (language IS NULL OR language IN ('', 'danish_audio', 'danish_subtitles'));
