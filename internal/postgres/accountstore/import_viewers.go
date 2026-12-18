package accountstore

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"uuid"
)

// ImportLegacyStreamingViewers performs an idempotent, atomic one-time import
// from a legacy viewers.json file. If an import has already run or viewers
// already exist in PostgreSQL, it returns (0, false, nil) without overwriting
// anything.
func (store *Accounts) ImportLegacyStreamingViewers(ctx context.Context, records []StreamingViewerRecord, sharedDisabled bool, now time.Time) (int, bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('media-manager-streaming-viewers-import', 0))`); err != nil {
		return 0, false, err
	}
	var alreadyImported bool
	err = tx.QueryRow(ctx, `
		SELECT COALESCE((SELECT imported_legacy_viewers_at IS NOT NULL FROM streaming_addon_settings WHERE singleton=true), false)
		    OR EXISTS(SELECT 1 FROM streaming_viewers)`).Scan(&alreadyImported)
	if err != nil {
		return 0, false, err
	}
	if alreadyImported {
		return 0, false, nil
	}
	inserted := 0
	for _, rec := range records {
		rec.Name = strings.TrimSpace(rec.Name)
		if rec.Profile == "kids" {
			// A legacy kids address always included the teen section (Unge).
			rec.Profile = "teen"
		}
		if !validViewerName(rec.Name) || !validViewerProfile(rec.Profile) {
			continue
		}
		if !validDolbyVision(rec.DolbyVision) {
			rec.DolbyVision = ""
		}
		if !validDevice(rec.Device) {
			rec.Device = ""
		}
		if !validLanguage(rec.Language) {
			rec.Language = ""
		}
		if len(rec.TokenHash) != 32 || len(rec.TokenCiphertext) < 29 || len(rec.TokenCiphertext) > 4096 {
			continue
		}
		if rec.ID == (uuid.UUID{}) {
			rec.ID = uuid.NewV7()
		}
		createdAt := rec.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = now
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO streaming_viewers
				(id, name, profile, token_hash, token_ciphertext, dolby_vision, device, language, max_concurrent_streams, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT DO NOTHING`,
			rec.ID.String(), rec.Name, rec.Profile,
			rec.TokenHash, rec.TokenCiphertext,
			rec.DolbyVision, rec.Device, rec.Language, rec.MaxConcurrentStreams,
			createdAt, now,
		)
		if err != nil {
			return 0, false, err
		}
		inserted += int(tag.RowsAffected())
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO streaming_addon_settings(singleton, shared_links_disabled, imported_legacy_viewers_at, updated_at)
		VALUES(true, $1, $2, $2)
		ON CONFLICT (singleton) DO UPDATE
		SET shared_links_disabled=EXCLUDED.shared_links_disabled,
		    imported_legacy_viewers_at=COALESCE(streaming_addon_settings.imported_legacy_viewers_at, EXCLUDED.imported_legacy_viewers_at),
		    updated_at=EXCLUDED.updated_at`,
		sharedDisabled, now,
	); err != nil {
		return 0, false, err
	}
	detail, _ := json.Marshal(map[string]any{"imported": inserted, "shared_links_disabled": sharedDisabled})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'system','streaming_viewer.legacy_imported','streaming_addon',$2,$3,$4)`,
		uuid.NewV7().String(), uuid.NewV7().String(), detail, now,
	); err != nil {
		return 0, false, err
	}
	return inserted, true, tx.Commit(ctx)
}
