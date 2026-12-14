-- Keep the original UUID even after a viewer is removed. A new viewer may
-- reuse a display name but must never inherit the old viewer's watches.
ALTER TABLE streaming_playback_history ADD COLUMN viewer_id uuid;

-- Bind only records with an existing matching profile at the time of playback.
-- Older, orphaned and shared-link rows retain their historical display label.
UPDATE streaming_playback_history AS h SET viewer_id = v.id
FROM streaming_viewers AS v
WHERE h.viewer <> '' AND lower(h.viewer) = lower(v.name)
  AND h.profile = v.profile AND h.started_at >= v.created_at;

CREATE INDEX streaming_playback_history_viewer_id_started_idx
    ON streaming_playback_history (viewer_id, started_at DESC)
    WHERE viewer_id IS NOT NULL;
