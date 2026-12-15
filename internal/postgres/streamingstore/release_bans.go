package streamingstore

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ReleaseBan is one release the owner banned from Nuvio/Stremio.
type ReleaseBan struct {
	TitleKey     string
	ReleaseKey   string
	ReleaseTitle string
	Reason       string
	ScopeKind    string
	ScopeIMDb    string
	ScopeTitle   string
	CreatedAt    time.Time
}

var ErrReleaseBanInvalid = errors.New("a ban needs a release name")

// AddReleaseBan bans a release (again: keeps the first time, updates the reason).
func (store *Streaming) AddReleaseBan(ctx context.Context, ban ReleaseBan, now time.Time) error {
	ban.TitleKey, ban.ReleaseKey, ban.ReleaseTitle = strings.TrimSpace(ban.TitleKey), strings.TrimSpace(ban.ReleaseKey), strings.TrimSpace(ban.ReleaseTitle)
	ban.ScopeKind, ban.ScopeIMDb, ban.ScopeTitle = strings.TrimSpace(ban.ScopeKind), strings.TrimSpace(ban.ScopeIMDb), strings.TrimSpace(ban.ScopeTitle)
	if ban.ReleaseKey == "" {
		ban.ReleaseKey = ban.TitleKey
	}
	if ban.TitleKey == "" || ban.ReleaseKey == "" || ban.ReleaseTitle == "" {
		return ErrReleaseBanInvalid
	}
	if len(ban.TitleKey) > 600 || len(ban.ReleaseKey) > 600 || len(ban.ReleaseTitle) > 500 || len(ban.ScopeKind) > 50 || len(ban.ScopeIMDb) > 100 || len(ban.ScopeTitle) > 300 {
		return ErrReleaseBanInvalid
	}
	if len([]rune(ban.Reason)) > 200 {
		ban.Reason = string([]rune(ban.Reason)[:200])
	}
	_, err := store.Pool.Exec(ctx, `INSERT INTO streaming_release_bans(title_key, release_key, release_title, reason, scope_kind, scope_imdb, scope_title, created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (title_key) DO UPDATE SET release_key=EXCLUDED.release_key, release_title=EXCLUDED.release_title, reason=EXCLUDED.reason,
			scope_kind=EXCLUDED.scope_kind, scope_imdb=EXCLUDED.scope_imdb, scope_title=EXCLUDED.scope_title`,
		ban.TitleKey, ban.ReleaseKey, ban.ReleaseTitle, ban.Reason, ban.ScopeKind, ban.ScopeIMDb, ban.ScopeTitle, now.UTC())
	return err
}

// RemoveReleaseBan lifts a ban.
func (store *Streaming) RemoveReleaseBan(ctx context.Context, titleKey string) error {
	_, err := store.Pool.Exec(ctx, `DELETE FROM streaming_release_bans WHERE title_key=$1`, titleKey)
	return err
}

// ReleaseBans lists every ban, newest first.
func (store *Streaming) ReleaseBans(ctx context.Context) ([]ReleaseBan, error) {
	rows, err := store.Pool.Query(ctx, `SELECT title_key, release_key, release_title, reason, scope_kind, scope_imdb, scope_title, created_at FROM streaming_release_bans ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bans := []ReleaseBan{}
	for rows.Next() {
		var ban ReleaseBan
		if err := rows.Scan(&ban.TitleKey, &ban.ReleaseKey, &ban.ReleaseTitle, &ban.Reason, &ban.ScopeKind, &ban.ScopeIMDb, &ban.ScopeTitle, &ban.CreatedAt); err != nil {
			return nil, err
		}
		if ban.ReleaseKey == "" {
			ban.ReleaseKey = ban.TitleKey
		}
		bans = append(bans, ban)
	}
	return bans, rows.Err()
}
