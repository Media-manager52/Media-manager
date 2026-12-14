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
	ReleaseTitle string
	Reason       string
	CreatedAt    time.Time
}

var ErrReleaseBanInvalid = errors.New("a ban needs a release name")

// AddReleaseBan bans a release (again: keeps the first time, updates the reason).
func (store *Streaming) AddReleaseBan(ctx context.Context, ban ReleaseBan, now time.Time) error {
	ban.TitleKey, ban.ReleaseTitle = strings.TrimSpace(ban.TitleKey), strings.TrimSpace(ban.ReleaseTitle)
	if ban.TitleKey == "" || ban.ReleaseTitle == "" || len(ban.TitleKey) > 300 || len(ban.ReleaseTitle) > 500 {
		return ErrReleaseBanInvalid
	}
	if len([]rune(ban.Reason)) > 200 {
		ban.Reason = string([]rune(ban.Reason)[:200])
	}
	_, err := store.Pool.Exec(ctx, `INSERT INTO streaming_release_bans(title_key, release_title, reason, created_at) VALUES($1,$2,$3,$4)
		ON CONFLICT (title_key) DO UPDATE SET reason=EXCLUDED.reason`, ban.TitleKey, ban.ReleaseTitle, ban.Reason, now.UTC())
	return err
}

// RemoveReleaseBan lifts a ban.
func (store *Streaming) RemoveReleaseBan(ctx context.Context, titleKey string) error {
	_, err := store.Pool.Exec(ctx, `DELETE FROM streaming_release_bans WHERE title_key=$1`, titleKey)
	return err
}

// ReleaseBans lists every ban, newest first.
func (store *Streaming) ReleaseBans(ctx context.Context) ([]ReleaseBan, error) {
	rows, err := store.Pool.Query(ctx, `SELECT title_key, release_title, reason, created_at FROM streaming_release_bans ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bans := []ReleaseBan{}
	for rows.Next() {
		var ban ReleaseBan
		if err := rows.Scan(&ban.TitleKey, &ban.ReleaseTitle, &ban.Reason, &ban.CreatedAt); err != nil {
			return nil, err
		}
		bans = append(bans, ban)
	}
	return bans, rows.Err()
}
