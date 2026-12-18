package measurementstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"uuid"
)

// StreamMeasurement is what Media Manager read from one exact indexer upload
// after AltMount prepared it: the file's tracks (ffprobe), the NFO that came
// with the upload and its subtitle files. It is keyed by the indexer and the
// indexer's own release id, so it never describes another upload, even one
// with the same name.
type StreamMeasurement struct {
	IntegrationID uuid.UUID
	NativeGUID    string
	// Part is the measured episode ("S01E02") of a series upload, "" for a
	// film: a season pack's episodes are separate files.
	Part      string
	Title     string
	NZBSHA256 [32]byte
	FileSize  int64
	// Outcome is "measured" or "unreadable" (ffprobe could not read the
	// file; the upload is not tried again for a while).
	Outcome    string
	Media      json.RawMessage
	MeasuredAt time.Time
}

// StreamMeasurementKey names one exact indexer upload (and episode).
type StreamMeasurementKey struct {
	IntegrationID uuid.UUID
	NativeGUID    string
	Part          string
}

// streamMeasurementRetention bounds the table: uploads older than this are
// rarely listed again, and a new measurement replaces a row anyway.
const streamMeasurementRetention = 180 * 24 * time.Hour

// SaveStreamMeasurement stores (or replaces) the measurement of one upload
// and prunes measurements past their retention.
func (store *Measurements) SaveStreamMeasurement(ctx context.Context, measurement StreamMeasurement) error {
	if measurement.NativeGUID == "" || measurement.MeasuredAt.IsZero() || (measurement.Outcome != "measured" && measurement.Outcome != "unreadable") {
		return errors.New("invalid stream measurement")
	}
	if len(measurement.Media) == 0 || !json.Valid(measurement.Media) {
		return errors.New("invalid stream measurement media")
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	now := measurement.MeasuredAt.UTC()
	if _, err := transaction.Exec(ctx, `DELETE FROM stream_media_measurements WHERE measured_at < $1`, time.Now().UTC().Add(-streamMeasurementRetention)); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `INSERT INTO stream_media_measurements(integration_id,native_guid,part,title,nzb_sha256,file_size,outcome,media,measured_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (integration_id,native_guid,part) DO UPDATE SET title=EXCLUDED.title, nzb_sha256=EXCLUDED.nzb_sha256,
			file_size=EXCLUDED.file_size, outcome=EXCLUDED.outcome, media=EXCLUDED.media, measured_at=EXCLUDED.measured_at`,
		measurement.IntegrationID.String(), measurement.NativeGUID, measurement.Part, measurement.Title, measurement.NZBSHA256[:],
		measurement.FileSize, measurement.Outcome, string(measurement.Media), now); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// StreamMeasurements returns the stored measurements of the given uploads.
// Uploads without one are absent from the map.
func (store *Measurements) StreamMeasurements(ctx context.Context, keys []StreamMeasurementKey) (map[StreamMeasurementKey]StreamMeasurement, error) {
	result := map[StreamMeasurementKey]StreamMeasurement{}
	if len(keys) == 0 {
		return result, nil
	}
	integrations := make([]string, 0, len(keys))
	guids := make([]string, 0, len(keys))
	parts := make([]string, 0, len(keys))
	seen := map[StreamMeasurementKey]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		integrations = append(integrations, key.IntegrationID.String())
		guids = append(guids, key.NativeGUID)
		parts = append(parts, key.Part)
	}
	rows, err := store.Pool.Query(ctx, `SELECT m.integration_id::text,m.native_guid,m.part,m.title,m.nzb_sha256,m.file_size,m.outcome,m.media,m.measured_at
		FROM stream_media_measurements m
		JOIN unnest($1::uuid[],$2::text[],$3::text[]) AS k(integration_id,native_guid,part)
			ON k.integration_id=m.integration_id AND k.native_guid=m.native_guid AND k.part=m.part`, integrations, guids, parts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var measurement StreamMeasurement
		var integration string
		var hash []byte
		if err := rows.Scan(&integration, &measurement.NativeGUID, &measurement.Part, &measurement.Title, &hash, &measurement.FileSize, &measurement.Outcome, &measurement.Media, &measurement.MeasuredAt); err != nil {
			return nil, err
		}
		if measurement.IntegrationID, err = uuid.Parse(integration); err != nil {
			return nil, err
		}
		if len(hash) != len(measurement.NZBSHA256) {
			return nil, errors.New("stored stream measurement has an invalid NZB hash")
		}
		copy(measurement.NZBSHA256[:], hash)
		result[StreamMeasurementKey{IntegrationID: measurement.IntegrationID, NativeGUID: measurement.NativeGUID, Part: measurement.Part}] = measurement
	}
	return result, rows.Err()
}

// StreamUploadMeasurements returns, for each requested episode of an upload
// (integration, GUID and part), the newest measurement of another episode of
// the same season in that upload. A season pack is one upload: by the upload
// rules every episode in it has the same spoken and subtitle languages, so
// one measured episode describes the languages of the season. Only the same
// season counts: a whole-series pack may have seasons in other languages.
// The result is keyed by the requested key.
func (store *Measurements) StreamUploadMeasurements(ctx context.Context, episodes []StreamMeasurementKey) (map[StreamMeasurementKey]StreamMeasurement, error) {
	result := map[StreamMeasurementKey]StreamMeasurement{}
	integrations := make([]string, 0, len(episodes))
	guids := make([]string, 0, len(episodes))
	parts := make([]string, 0, len(episodes))
	seen := map[StreamMeasurementKey]bool{}
	for _, episode := range episodes {
		if episode.Part == "" || seen[episode] {
			continue
		}
		seen[episode] = true
		integrations = append(integrations, episode.IntegrationID.String())
		guids = append(guids, episode.NativeGUID)
		parts = append(parts, episode.Part)
	}
	if len(guids) == 0 {
		return result, nil
	}
	rows, err := store.Pool.Query(ctx, `SELECT DISTINCT ON (k.integration_id,k.native_guid,k.part) k.part,m.integration_id::text,m.native_guid,m.part,m.title,m.nzb_sha256,m.file_size,m.outcome,m.media,m.measured_at
		FROM unnest($1::uuid[],$2::text[],$3::text[]) AS k(integration_id,native_guid,part)
		JOIN stream_media_measurements m
			ON k.integration_id=m.integration_id AND k.native_guid=m.native_guid
			AND m.part<>'' AND split_part(m.part,'E',1)=split_part(k.part,'E',1)
		WHERE m.outcome='measured'
		ORDER BY k.integration_id,k.native_guid,k.part,m.measured_at DESC`, integrations, guids, parts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var measurement StreamMeasurement
		var requested, integration string
		var hash []byte
		if err := rows.Scan(&requested, &integration, &measurement.NativeGUID, &measurement.Part, &measurement.Title, &hash, &measurement.FileSize, &measurement.Outcome, &measurement.Media, &measurement.MeasuredAt); err != nil {
			return nil, err
		}
		if measurement.IntegrationID, err = uuid.Parse(integration); err != nil {
			return nil, err
		}
		if len(hash) != len(measurement.NZBSHA256) {
			return nil, errors.New("stored stream measurement has an invalid NZB hash")
		}
		copy(measurement.NZBSHA256[:], hash)
		result[StreamMeasurementKey{IntegrationID: measurement.IntegrationID, NativeGUID: measurement.NativeGUID, Part: requested}] = measurement
	}
	return result, rows.Err()
}
