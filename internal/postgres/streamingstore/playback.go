package streamingstore

import (
	"context"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

// PlaybackHistoryRecord is one finished playback session persisted in PostgreSQL.
type PlaybackHistoryRecord struct {
	ID              uuid.UUID
	SessionKey      string
	ViewerID        string
	Viewer          string
	Profile         string
	Kind            string
	Title           string
	Year            int
	Season          int
	Episode         int
	IMDb            string
	Poster          string
	Release         string
	Source          string
	Indexer         string
	Quality         string
	SizeBytes       int64
	PositionBytes   int64
	DurationSeconds float64
	BytesSent       int64
	PeakBPS         int64
	TTFBMs          *int64
	State           string
	FailureCode     string
	Device          string
	Address         string
	StartedAt       time.Time
	LastActivity    time.Time
	EndedAt         *time.Time
}

const playbackHistoryColumns = `id::text,session_key,COALESCE(viewer_id::text,''),COALESCE((SELECT v.name FROM streaming_viewers v WHERE v.id=viewer_id), viewer),profile,kind,title,year,season,episode,imdb_id,poster,release_title,source,indexer_name,quality,size_bytes,position_bytes,duration_seconds,bytes_sent,peak_bps,ttfb_ms,state,failure_code,device,address,started_at,last_activity,ended_at`

func scanPlaybackHistory(row dbcore.RowScanner) (PlaybackHistoryRecord, error) {
	var rec PlaybackHistoryRecord
	var idText string
	var ttfb *int32
	err := row.Scan(
		&idText, &rec.SessionKey, &rec.ViewerID, &rec.Viewer, &rec.Profile,
		&rec.Kind, &rec.Title, &rec.Year, &rec.Season, &rec.Episode,
		&rec.IMDb, &rec.Poster, &rec.Release, &rec.Source, &rec.Indexer, &rec.Quality,
		&rec.SizeBytes, &rec.PositionBytes, &rec.DurationSeconds, &rec.BytesSent, &rec.PeakBPS,
		&ttfb, &rec.State, &rec.FailureCode, &rec.Device, &rec.Address,
		&rec.StartedAt, &rec.LastActivity, &rec.EndedAt,
	)
	if err != nil {
		return PlaybackHistoryRecord{}, err
	}
	rec.ID, err = uuid.Parse(idText)
	if err != nil {
		return PlaybackHistoryRecord{}, err
	}
	if ttfb != nil {
		v := int64(*ttfb)
		rec.TTFBMs = &v
	}
	return rec, nil
}

func normalizePlaybackRecord(rec PlaybackHistoryRecord) PlaybackHistoryRecord {
	if rec.ID == (uuid.UUID{}) {
		rec.ID = uuid.NewV7()
	}
	if rec.Profile != "kids" {
		rec.Profile = "main"
	}
	if rec.State == "" {
		rec.State = "stopped"
	}
	if rec.SizeBytes < 0 {
		rec.SizeBytes = 0
	}
	if rec.PositionBytes < 0 {
		rec.PositionBytes = 0
	}
	if rec.DurationSeconds < 0 {
		rec.DurationSeconds = 0
	}
	if rec.BytesSent < 0 {
		rec.BytesSent = 0
	}
	if rec.PeakBPS < 0 {
		rec.PeakBPS = 0
	}
	if rec.TTFBMs != nil && *rec.TTFBMs < 0 {
		rec.TTFBMs = nil
	}
	if rec.StartedAt.IsZero() {
		rec.StartedAt = time.Now().UTC()
	}
	if rec.LastActivity.IsZero() {
		rec.LastActivity = rec.StartedAt
	}
	rec.StartedAt = rec.StartedAt.UTC()
	rec.LastActivity = rec.LastActivity.UTC()
	if rec.EndedAt != nil {
		ended := rec.EndedAt.UTC()
		rec.EndedAt = &ended
	}
	return rec
}

func nullableTTFB(v *int64) any {
	if v == nil || *v < 0 {
		return nil
	}
	if *v > 2_000_000_000 {
		return int32(2_000_000_000)
	}
	return int32(*v)
}

// ListStreamingPlaybackHistory returns recent finished playback sessions, newest first.
func (store *Streaming) ListStreamingPlaybackHistory(ctx context.Context, since time.Time, limit int) ([]PlaybackHistoryRecord, error) {
	if limit < 1 || limit > 5000 {
		limit = 2000
	}
	rows, err := store.Pool.Query(ctx,
		`SELECT `+playbackHistoryColumns+` FROM streaming_playback_history WHERE started_at >= $1 ORDER BY started_at DESC, id DESC LIMIT $2`,
		since.UTC(), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []PlaybackHistoryRecord{}
	for rows.Next() {
		rec, err := scanPlaybackHistory(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// UpsertStreamingPlaybackHistory inserts or updates one finished playback row.
func (store *Streaming) UpsertStreamingPlaybackHistory(ctx context.Context, rec PlaybackHistoryRecord) error {
	rec = normalizePlaybackRecord(rec)
	_, err := store.Pool.Exec(ctx, `
		INSERT INTO streaming_playback_history (
			id, session_key, viewer, profile, kind, title, year, season, episode,
			imdb_id, poster, release_title, source, indexer_name, quality,
			size_bytes, position_bytes, duration_seconds, bytes_sent, peak_bps,
			ttfb_ms, state, failure_code, device, address,
			started_at, last_activity, ended_at,viewer_id
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,
			$10,$11,$12,$13,$14,$15,
			$16,$17,$18,$19,$20,
			$21,$22,$23,$24,$25,
			$26,$27,$28,NULLIF($29::text,'')::uuid
		)
		ON CONFLICT (id) DO UPDATE SET
			session_key = EXCLUDED.session_key,
			viewer = EXCLUDED.viewer,
			profile = EXCLUDED.profile,
			kind = EXCLUDED.kind,
			title = EXCLUDED.title,
			year = EXCLUDED.year,
			season = EXCLUDED.season,
			episode = EXCLUDED.episode,
			imdb_id = EXCLUDED.imdb_id,
			poster = EXCLUDED.poster,
			release_title = EXCLUDED.release_title,
			source = EXCLUDED.source,
			indexer_name = EXCLUDED.indexer_name,
			quality = EXCLUDED.quality,
			size_bytes = EXCLUDED.size_bytes,
			position_bytes = EXCLUDED.position_bytes,
			duration_seconds = EXCLUDED.duration_seconds,
			bytes_sent = EXCLUDED.bytes_sent,
			peak_bps = GREATEST(streaming_playback_history.peak_bps, EXCLUDED.peak_bps),
			ttfb_ms = COALESCE(streaming_playback_history.ttfb_ms, EXCLUDED.ttfb_ms),
			state = EXCLUDED.state,
			failure_code = EXCLUDED.failure_code,
			device = EXCLUDED.device,
			address = EXCLUDED.address,
			started_at = LEAST(streaming_playback_history.started_at, EXCLUDED.started_at),
			last_activity = GREATEST(streaming_playback_history.last_activity, EXCLUDED.last_activity),
			ended_at = COALESCE(EXCLUDED.ended_at, streaming_playback_history.ended_at)`,
		rec.ID.String(), rec.SessionKey, rec.Viewer, rec.Profile, rec.Kind, rec.Title, rec.Year, rec.Season, rec.Episode,
		rec.IMDb, rec.Poster, rec.Release, rec.Source, rec.Indexer, rec.Quality,
		rec.SizeBytes, rec.PositionBytes, rec.DurationSeconds, rec.BytesSent, rec.PeakBPS,
		nullableTTFB(rec.TTFBMs), rec.State, rec.FailureCode, rec.Device, rec.Address,
		rec.StartedAt, rec.LastActivity, rec.EndedAt, rec.ViewerID,
	)
	return err
}

// RenameStreamingPlaybackViewer moves finished playback history to a renamed viewer.
func (store *Streaming) RenameStreamingPlaybackViewer(ctx context.Context, viewerID, newName string) (int, error) {
	viewerID = strings.TrimSpace(viewerID)
	newName = strings.TrimSpace(newName)
	if viewerID == "" || newName == "" {
		return 0, nil
	}
	tag, err := store.Pool.Exec(ctx, `UPDATE streaming_playback_history SET viewer=$2 WHERE viewer_id=$1::uuid AND viewer<>$2`, viewerID, newName)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// DeleteSharedStreamingPlaybackHistory deletes finished sessions recorded on a
// profile-wide shared link (viewer = ”).
func (store *Streaming) DeleteSharedStreamingPlaybackHistory(ctx context.Context) (int, error) {
	tag, err := store.Pool.Exec(ctx, `DELETE FROM streaming_playback_history WHERE viewer=''`)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// PruneStreamingPlaybackHistory removes sessions older than keepAfter or beyond
// maxRows newest entries.
func (store *Streaming) PruneStreamingPlaybackHistory(ctx context.Context, keepAfter time.Time, maxRows int) error {
	if _, err := store.Pool.Exec(ctx, `DELETE FROM streaming_playback_history WHERE started_at < $1`, keepAfter.UTC()); err != nil {
		return err
	}
	if maxRows > 0 {
		_, err := store.Pool.Exec(ctx, `
			DELETE FROM streaming_playback_history
			WHERE id IN (
				SELECT id FROM streaming_playback_history
				ORDER BY started_at DESC, id DESC
				OFFSET $1
			)`, maxRows)
		return err
	}
	return nil
}

// ImportLegacyPlaybackHistory performs an idempotent, atomic one-time import
// from a legacy playback-history.json file.
func (store *Streaming) ImportLegacyPlaybackHistory(ctx context.Context, records []PlaybackHistoryRecord, now time.Time) (int, bool, error) {
	const importKey = "playback-history"
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('media-manager-streaming-import:' || $1, 0))`, importKey); err != nil {
		return 0, false, err
	}
	var already bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM streaming_legacy_imports WHERE import_key=$1) OR EXISTS(SELECT 1 FROM streaming_playback_history)`, importKey).Scan(&already); err != nil {
		return 0, false, err
	}
	if already {
		return 0, false, nil
	}
	inserted := 0
	for _, raw := range records {
		rec := normalizePlaybackRecord(raw)
		tag, err := tx.Exec(ctx, `
			INSERT INTO streaming_playback_history (
				id, session_key, viewer, profile, kind, title, year, season, episode,
				imdb_id, poster, release_title, source, indexer_name, quality,
				size_bytes, position_bytes, duration_seconds, bytes_sent, peak_bps,
				ttfb_ms, state, failure_code, device, address,
				started_at, last_activity, ended_at,viewer_id
			) VALUES (
				$1,$2,$3,$4,$5,$6,$7,$8,$9,
				$10,$11,$12,$13,$14,$15,
				$16,$17,$18,$19,$20,
				$21,$22,$23,$24,$25,
				$26,$27,$28,(SELECT id FROM streaming_viewers WHERE lower(name)=lower($3) AND profile=$4 AND created_at<=$26)
   ) ON CONFLICT (id) DO NOTHING`,
			rec.ID.String(), rec.SessionKey, rec.Viewer, rec.Profile, rec.Kind, rec.Title, rec.Year, rec.Season, rec.Episode,
			rec.IMDb, rec.Poster, rec.Release, rec.Source, rec.Indexer, rec.Quality,
			rec.SizeBytes, rec.PositionBytes, rec.DurationSeconds, rec.BytesSent, rec.PeakBPS,
			nullableTTFB(rec.TTFBMs), rec.State, rec.FailureCode, rec.Device, rec.Address,
			rec.StartedAt, rec.LastActivity, rec.EndedAt,
		)
		if err != nil {
			return 0, false, err
		}
		inserted += int(tag.RowsAffected())
	}
	if _, err := tx.Exec(ctx, `INSERT INTO streaming_legacy_imports(import_key, imported_count, imported_at) VALUES($1,$2,$3)`, importKey, inserted, now); err != nil {
		return 0, false, err
	}
	return inserted, true, tx.Commit(ctx)
}
