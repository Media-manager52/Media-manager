package streamingstore

import (
	"context"
	"strings"
	"time"
)

// ReleaseHealthRecord is one durable blocked, dead or probed release decision
// for a streaming profile.
type ReleaseHealthRecord struct {
	Profile      string
	HealthKey    string
	Status       string // "blocked", "dead" or "probed"
	Indexer      string
	ReleaseTitle string
	RecordedAt   time.Time
	ExpiresAt    time.Time
}

func normalizeHealthProfile(profile string) string {
	if profile == "kids" {
		return "kids"
	}
	return "main"
}

func validHealthStatus(status string) bool {
	return status == "blocked" || status == "dead" || status == "probed"
}

// LoadStreamReleaseHealth prunes expired rows for profile and returns all
// currently active health records.
func (store *Streaming) LoadStreamReleaseHealth(ctx context.Context, profile string, now time.Time) ([]ReleaseHealthRecord, error) {
	profile = normalizeHealthProfile(profile)
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	if _, err := store.Pool.Exec(ctx, `DELETE FROM stream_release_health WHERE profile=$1 AND expires_at <= $2`, profile, now); err != nil {
		return nil, err
	}
	rows, err := store.Pool.Query(ctx, `
		SELECT profile, health_key, status, indexer_name, release_title, recorded_at, expires_at
		FROM stream_release_health
		WHERE profile=$1 AND expires_at > $2`,
		profile, now,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ReleaseHealthRecord{}
	for rows.Next() {
		var rec ReleaseHealthRecord
		if err := rows.Scan(&rec.Profile, &rec.HealthKey, &rec.Status, &rec.Indexer, &rec.ReleaseTitle, &rec.RecordedAt, &rec.ExpiresAt); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// releaseFailureEventRetention bounds the durable failure history. The owner's
// Indexer-ROI reads the last 30 days; keeping a quarter gives the query room
// after restarts and avoids an unbounded table.
const releaseFailureEventRetention = 90 * 24 * time.Hour

// UpsertStreamReleaseHealth persists one release health decision in O(1).
// A dead or blocked decision is also appended to stream_release_failure_events
// so the 30-day Indexer-ROI keeps counting it after the cache row is later
// overwritten to probed, deleted, or pruned on expiry.
func (store *Streaming) UpsertStreamReleaseHealth(ctx context.Context, rec ReleaseHealthRecord) error {
	rec.Profile = normalizeHealthProfile(rec.Profile)
	rec.HealthKey = strings.TrimSpace(rec.HealthKey)
	if rec.HealthKey == "" || !validHealthStatus(rec.Status) {
		return nil
	}
	if rec.RecordedAt.IsZero() {
		rec.RecordedAt = time.Now().UTC()
	}
	rec.RecordedAt = rec.RecordedAt.UTC()
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	const upsertSQL = `
		INSERT INTO stream_release_health(profile, health_key, status, indexer_name, release_title, recorded_at, expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (profile, health_key) DO UPDATE SET
			status = EXCLUDED.status,
			indexer_name = CASE WHEN EXCLUDED.indexer_name <> '' THEN EXCLUDED.indexer_name ELSE stream_release_health.indexer_name END,
			release_title = CASE WHEN EXCLUDED.release_title <> '' THEN EXCLUDED.release_title ELSE stream_release_health.release_title END,
			recorded_at = EXCLUDED.recorded_at,
			expires_at = EXCLUDED.expires_at
		WHERE EXCLUDED.status = 'dead'
			OR stream_release_health.status <> 'dead'
			OR stream_release_health.expires_at <= EXCLUDED.recorded_at`
	if rec.Status == "probed" {
		_, err := store.Pool.Exec(ctx, upsertSQL, rec.Profile, rec.HealthKey, rec.Status, rec.Indexer, rec.ReleaseTitle, rec.RecordedAt, rec.ExpiresAt)
		return err
	}
	transaction, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer transaction.Rollback(ctx)
	if _, err := transaction.Exec(ctx, upsertSQL, rec.Profile, rec.HealthKey, rec.Status, rec.Indexer, rec.ReleaseTitle, rec.RecordedAt, rec.ExpiresAt); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `
		INSERT INTO stream_release_failure_events(profile, health_key, status, indexer_name, release_title, recorded_at)
		VALUES($1,$2,$3,$4,$5,$6)
		ON CONFLICT (profile, health_key, status, recorded_at) DO NOTHING`,
		rec.Profile, rec.HealthKey, rec.Status, rec.Indexer, rec.ReleaseTitle, rec.RecordedAt); err != nil {
		return err
	}
	if _, err := transaction.Exec(ctx, `DELETE FROM stream_release_failure_events WHERE recorded_at < $1`, time.Now().UTC().Add(-releaseFailureEventRetention)); err != nil {
		return err
	}
	return transaction.Commit(ctx)
}

// DeleteStreamReleaseHealth removes one release health decision in O(1).
func (store *Streaming) DeleteStreamReleaseHealth(ctx context.Context, profile, healthKey string) error {
	profile = normalizeHealthProfile(profile)
	healthKey = strings.TrimSpace(healthKey)
	if healthKey == "" {
		return nil
	}
	_, err := store.Pool.Exec(ctx, `DELETE FROM stream_release_health WHERE profile=$1 AND health_key=$2`, profile, healthKey)
	return err
}

// ImportLegacyReleaseHealth performs an idempotent one-time import from a
// profile's legacy release-health.json file.
func (store *Streaming) ImportLegacyReleaseHealth(ctx context.Context, profile string, records []ReleaseHealthRecord, now time.Time) (int, bool, error) {
	profile = normalizeHealthProfile(profile)
	importKey := "release-health:" + profile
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
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM streaming_legacy_imports WHERE import_key=$1) OR EXISTS(SELECT 1 FROM stream_release_health WHERE profile=$2)`, importKey, profile).Scan(&already); err != nil {
		return 0, false, err
	}
	if already {
		return 0, false, nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stream_release_failure_events WHERE recorded_at < $1`, now.Add(-releaseFailureEventRetention)); err != nil {
		return 0, false, err
	}
	inserted := 0
	for _, rec := range records {
		rec.HealthKey = strings.TrimSpace(rec.HealthKey)
		if rec.HealthKey == "" || !validHealthStatus(rec.Status) || !rec.ExpiresAt.After(now) {
			continue
		}
		if rec.RecordedAt.IsZero() {
			rec.RecordedAt = now
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO stream_release_health(profile, health_key, status, indexer_name, release_title, recorded_at, expires_at)
			VALUES($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (profile, health_key) DO NOTHING`,
			profile, rec.HealthKey, rec.Status, rec.Indexer, rec.ReleaseTitle, rec.RecordedAt.UTC(), rec.ExpiresAt.UTC(),
		)
		if err != nil {
			return 0, false, err
		}
		inserted += int(tag.RowsAffected())
		if rec.Status == "dead" || rec.Status == "blocked" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO stream_release_failure_events(profile, health_key, status, indexer_name, release_title, recorded_at)
				VALUES($1,$2,$3,$4,$5,$6)
				ON CONFLICT (profile, health_key, status, recorded_at) DO NOTHING`,
				profile, rec.HealthKey, rec.Status, rec.Indexer, rec.ReleaseTitle, rec.RecordedAt.UTC()); err != nil {
				return 0, false, err
			}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO streaming_legacy_imports(import_key, imported_count, imported_at) VALUES($1,$2,$3)`, importKey, inserted, now); err != nil {
		return 0, false, err
	}
	return inserted, true, tx.Commit(ctx)
}
