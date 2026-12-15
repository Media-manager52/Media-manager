package streamingstore

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ReleaseFailure is a release that a viewer reported would not start. It is
// skipped for one media title until it expires or the owner lifts it.
type ReleaseFailure struct {
	ScopeKey     string
	ReleaseKey   string
	ReleaseTitle string
	ScopeKind    string
	ScopeIMDb    string
	ScopeTitle   string
	Reason       string
	RecordedAt   time.Time
	ExpiresAt    time.Time
}

var ErrReleaseFailureInvalid = errors.New("a release failure needs a title scope and a release name")

// AddReleaseFailure marks a release as failed for one title (again: updates
// when it was recorded and when it expires).
func (store *Streaming) AddReleaseFailure(ctx context.Context, failure ReleaseFailure, now time.Time) error {
	failure.ScopeKey, failure.ReleaseKey = strings.TrimSpace(failure.ScopeKey), strings.TrimSpace(failure.ReleaseKey)
	failure.ReleaseTitle, failure.Reason = strings.TrimSpace(failure.ReleaseTitle), strings.TrimSpace(failure.Reason)
	failure.ScopeKind, failure.ScopeIMDb, failure.ScopeTitle = strings.TrimSpace(failure.ScopeKind), strings.TrimSpace(failure.ScopeIMDb), strings.TrimSpace(failure.ScopeTitle)
	if failure.ScopeKey == "" || failure.ReleaseKey == "" || failure.ReleaseTitle == "" {
		return ErrReleaseFailureInvalid
	}
	if len(failure.ScopeKey) > 200 || len(failure.ReleaseKey) > 600 || len(failure.ReleaseTitle) > 500 || len(failure.ScopeKind) > 50 || len(failure.ScopeIMDb) > 100 || len(failure.ScopeTitle) > 300 {
		return ErrReleaseFailureInvalid
	}
	if len([]rune(failure.Reason)) > 200 {
		failure.Reason = string([]rune(failure.Reason)[:200])
	}
	if failure.RecordedAt.IsZero() {
		failure.RecordedAt = now
	}
	if failure.RecordedAt.IsZero() {
		failure.RecordedAt = time.Now()
	}
	if failure.ExpiresAt.IsZero() || !failure.ExpiresAt.After(failure.RecordedAt) {
		failure.ExpiresAt = failure.RecordedAt.Add(7 * 24 * time.Hour)
	}
	_, err := store.Pool.Exec(ctx, `INSERT INTO streaming_release_failures(scope_key, release_key, release_title, scope_kind, scope_imdb, scope_title, reason, recorded_at, expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (scope_key, release_key) DO UPDATE SET release_title=EXCLUDED.release_title, scope_kind=EXCLUDED.scope_kind,
			scope_imdb=EXCLUDED.scope_imdb, scope_title=EXCLUDED.scope_title, reason=EXCLUDED.reason,
			recorded_at=EXCLUDED.recorded_at, expires_at=EXCLUDED.expires_at`,
		failure.ScopeKey, failure.ReleaseKey, failure.ReleaseTitle, failure.ScopeKind, failure.ScopeIMDb, failure.ScopeTitle, failure.Reason, failure.RecordedAt.UTC(), failure.ExpiresAt.UTC())
	return err
}

// RemoveReleaseFailure clears a title-scoped failure.
func (store *Streaming) RemoveReleaseFailure(ctx context.Context, scopeKey, releaseKey string) error {
	_, err := store.Pool.Exec(ctx, `DELETE FROM streaming_release_failures WHERE scope_key=$1 AND release_key=$2`, strings.TrimSpace(scopeKey), strings.TrimSpace(releaseKey))
	return err
}

// ReleaseFailures lists active title-scoped failures, newest first, and
// removes the ones that have expired.
func (store *Streaming) ReleaseFailures(ctx context.Context, now time.Time) ([]ReleaseFailure, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	if _, err := store.Pool.Exec(ctx, `DELETE FROM streaming_release_failures WHERE expires_at <= $1`, now); err != nil {
		return nil, err
	}
	rows, err := store.Pool.Query(ctx, `SELECT scope_key, release_key, release_title, scope_kind, scope_imdb, scope_title, reason, recorded_at, expires_at
		FROM streaming_release_failures WHERE expires_at > $1 ORDER BY recorded_at DESC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	failures := []ReleaseFailure{}
	for rows.Next() {
		var failure ReleaseFailure
		if err := rows.Scan(&failure.ScopeKey, &failure.ReleaseKey, &failure.ReleaseTitle, &failure.ScopeKind, &failure.ScopeIMDb, &failure.ScopeTitle,
			&failure.Reason, &failure.RecordedAt, &failure.ExpiresAt); err != nil {
			return nil, err
		}
		failures = append(failures, failure)
	}
	return failures, rows.Err()
}
