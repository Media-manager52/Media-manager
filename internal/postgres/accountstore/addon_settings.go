package accountstore

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// GetStreamingAddonSettings returns addon-wide link access settings.
func (store *Accounts) GetStreamingAddonSettings(ctx context.Context) (StreamingAddonSettings, error) {
	var settings StreamingAddonSettings
	err := store.Pool.QueryRow(ctx, `SELECT shared_links_disabled, imported_legacy_viewers_at, updated_at FROM streaming_addon_settings WHERE singleton=true`).
		Scan(&settings.SharedLinksDisabled, &settings.ImportedLegacyViewersAt, &settings.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingAddonSettings{}, nil
	}
	return settings, err
}

// SetStreamingSharedLinksDisabled persists whether profile-wide shared links
// are disabled while personal viewer links stay active.
func (store *Accounts) SetStreamingSharedLinksDisabled(ctx context.Context, disabled bool, now time.Time) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	_, err := store.Pool.Exec(ctx, `
		INSERT INTO streaming_addon_settings(singleton, shared_links_disabled, updated_at)
		VALUES(true, $1, $2)
		ON CONFLICT (singleton) DO UPDATE
		SET shared_links_disabled=EXCLUDED.shared_links_disabled,
		    updated_at=EXCLUDED.updated_at`,
		disabled, now.UTC(),
	)
	return err
}
