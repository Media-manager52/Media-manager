package streamingstore

import (
	"context"
	"time"
)

// IndexerROIUsage is the streaming evidence per indexer integration over a
// window: uploads viewers played to the end, measured Danish audio and
// recorded release failures. Searches and API budgets live with the rest of
// the indexer statistics in internal/postgres.
type IndexerROIUsage struct {
	FinishedUploads int
	Measured        int
	DanishAudio     int
	MissingArticles int
	StartFailures   int
	// AmbiguousName is true when name-only evidence in the window (viewer
	// playback or release failures) was omitted because several integrations
	// share the display name.
	AmbiguousName bool
}

// IndexerROIUsageStats aggregates the streaming evidence recorded since the
// cutoff: distinct uploads whose playback reached at least 90 % of the file
// (the same share Min side uses for "Set"), measured uploads per integration,
// how many had Danish programme audio, and releases recorded as dead (missing
// Usenet articles) or blocked (could not start) in the durable failure-event
// history. Reads only.
func (store *Streaming) IndexerROIUsageStats(ctx context.Context, since time.Time) (map[string]IndexerROIUsage, error) {
	result := map[string]IndexerROIUsage{}
	idsByName, err := store.indexerIDsByName(ctx)
	if err != nil {
		return nil, err
	}
	// Playback history and failure events remember the indexer's display name,
	// not its integration id. Attribute those rows only when the name belongs to
	// exactly one indexer, so two integrations sharing a name never count the
	// same playback or failure twice; mark both rows so the omission is visible.
	attributeName := func(name string, apply func(*IndexerROIUsage)) {
		ids := idsByName[name]
		if len(ids) == 0 {
			return
		}
		if len(ids) > 1 {
			for _, id := range ids {
				usage := result[id]
				usage.AmbiguousName = true
				result[id] = usage
			}
			return
		}
		usage := result[ids[0]]
		apply(&usage)
		result[ids[0]] = usage
	}

	measurements, err := store.Pool.Query(ctx, `
		SELECT measurement.integration_id::text, count(*), count(*) FILTER (WHERE `+danishAudioTrackSQL+`)
		FROM stream_media_measurements measurement
		WHERE measurement.outcome = 'measured' AND measurement.measured_at >= $1
		GROUP BY 1`, since)
	if err != nil {
		return nil, err
	}
	for measurements.Next() {
		var id string
		var measured, danishAudio int
		if err := measurements.Scan(&id, &measured, &danishAudio); err != nil {
			measurements.Close()
			return nil, err
		}
		usage := result[id]
		usage.Measured, usage.DanishAudio = measured, danishAudio
		result[id] = usage
	}
	if err := measurements.Err(); err != nil {
		measurements.Close()
		return nil, err
	}
	measurements.Close()

	playbacks, err := store.Pool.Query(ctx, `
		SELECT indexer_name, count(DISTINCT COALESCE(NULLIF(release_title, ''), session_key))
		FROM streaming_playback_history
		WHERE started_at >= $1 AND indexer_name <> '' AND size_bytes > 0
			AND position_bytes * 10 >= size_bytes * 9 AND failure_code = ''
		GROUP BY 1`, since)
	if err != nil {
		return nil, err
	}
	for playbacks.Next() {
		var name string
		var finished int
		if err := playbacks.Scan(&name, &finished); err != nil {
			playbacks.Close()
			return nil, err
		}
		attributeName(name, func(usage *IndexerROIUsage) { usage.FinishedUploads += finished })
	}
	if err := playbacks.Err(); err != nil {
		playbacks.Close()
		return nil, err
	}
	playbacks.Close()

	health, err := store.Pool.Query(ctx, `
		SELECT indexer_name,
			count(DISTINCT health_key) FILTER (WHERE status = 'dead'),
			count(DISTINCT health_key) FILTER (WHERE status = 'blocked')
		FROM stream_release_failure_events
		WHERE recorded_at >= $1 AND indexer_name <> ''
		GROUP BY 1`, since)
	if err != nil {
		return nil, err
	}
	for health.Next() {
		var name string
		var missingArticles, startFailures int
		if err := health.Scan(&name, &missingArticles, &startFailures); err != nil {
			health.Close()
			return nil, err
		}
		attributeName(name, func(usage *IndexerROIUsage) {
			usage.MissingArticles += missingArticles
			usage.StartFailures += startFailures
		})
	}
	if err := health.Err(); err != nil {
		health.Close()
		return nil, err
	}
	health.Close()
	return result, nil
}

func (store *Streaming) indexerIDsByName(ctx context.Context) (map[string][]string, error) {
	rows, err := store.Pool.Query(ctx, `SELECT id::text, name FROM integration_instances WHERE kind IN ('newznab', 'oldboys')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idsByName := map[string][]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		idsByName[name] = append(idsByName[name], id)
	}
	return idsByName, rows.Err()
}
