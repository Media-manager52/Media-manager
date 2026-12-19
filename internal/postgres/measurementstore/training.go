package measurementstore

import (
	"context"
	"encoding/json"
)

// StreamSample omits paths, credentials, native provider IDs and viewer data.
type StreamSample struct {
	Title, Indexer, Outcome string
	Media                   json.RawMessage
}

// RecentStreamSamples supplies a bounded training set. One upload gets
// one vote even if mirrored by several providers or used for a whole season.
func (s *Measurements) RecentStreamSamples(ctx context.Context) ([]StreamSample, error) {
	rows, err := s.Pool.Query(ctx, `SELECT title, name, outcome, media
  FROM (SELECT DISTINCT ON (m.nzb_sha256) m.title, i.name, m.outcome,
    m.measured_at, m.media - 'file' - 'subtitles' - 'nfo_subtitles' AS media
   FROM stream_media_measurements m JOIN integration_instances i ON i.id=m.integration_id
   WHERE m.measured_at > now() - interval '180 days' AND m.media->>'version'='1'
   ORDER BY m.nzb_sha256, m.measured_at DESC, m.integration_id, m.native_guid, m.part) sample
  ORDER BY measured_at DESC, name, title LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StreamSample
	for rows.Next() {
		var row StreamSample
		if err := rows.Scan(&row.Title, &row.Indexer, &row.Outcome, &row.Media); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
