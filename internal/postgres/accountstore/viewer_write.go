package accountstore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// CreateStreamingViewer inserts one personal viewer and writes a secret-free audit entry.
func (store *Accounts) CreateStreamingViewer(ctx context.Context, rec StreamingViewerRecord) (StreamingViewerRecord, error) {
	rec.Name = strings.TrimSpace(rec.Name)
	if !validViewerName(rec.Name) || !validViewerProfile(rec.Profile) || !validDolbyVision(rec.DolbyVision) || !validDevice(rec.Device) || !validLanguage(rec.Language) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if len(rec.TokenHash) != 32 || len(rec.TokenCiphertext) < 29 || len(rec.TokenCiphertext) > 4096 {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if rec.MaxConcurrentStreams < 0 || rec.MaxConcurrentStreams > 5 {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if rec.ID == (uuid.UUID{}) {
		rec.ID = uuid.NewV7()
	}
	now := time.Now().UTC()
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = now
	}
	if rec.UpdatedAt.IsZero() {
		rec.UpdatedAt = rec.CreatedAt
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO streaming_viewers
			(id, name, profile, token_hash, token_ciphertext, dolby_vision, device, language, max_concurrent_streams, created_at, updated_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		rec.ID.String(), rec.Name, rec.Profile,
		rec.TokenHash, rec.TokenCiphertext,
		rec.DolbyVision, rec.Device, rec.Language, rec.MaxConcurrentStreams,
		rec.CreatedAt.UTC(), rec.UpdatedAt.UTC(), utcOrNil(rec.ExpiresAt),
	)
	if isUniqueViolation(err) {
		return StreamingViewerRecord{}, ErrViewerExists
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	detail, _ := json.Marshal(map[string]string{"name": rec.Name, "profile": rec.Profile})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.created','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), rec.ID.String(), detail, rec.UpdatedAt.UTC(),
	); err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, tx.Commit(ctx)
}

// UpdateStreamingViewer renames a viewer and/or updates playback preferences in
// one transaction while keeping their token and history identity intact.
func (store *Accounts) UpdateStreamingViewer(ctx context.Context, currentName string, nextName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time, now time.Time) (StreamingViewerRecord, error) {
	currentName = strings.TrimSpace(currentName)
	if currentName == "" {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if nextName != nil {
		trimmed := strings.TrimSpace(*nextName)
		if !validViewerName(trimmed) {
			return StreamingViewerRecord{}, ErrViewerInvalid
		}
		nextName = &trimmed
	}
	if dolbyVision != nil && !validDolbyVision(*dolbyVision) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if device != nil && !validDevice(*device) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if maxStreams != nil && (*maxStreams < 0 || *maxStreams > 5) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if profile != nil && !validViewerProfile(*profile) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	defer tx.Rollback(ctx)
	rec, err := scanStreamingViewer(tx.QueryRow(ctx, `SELECT `+viewerColumns+` FROM streaming_viewers WHERE lower(name)=lower($1) FOR UPDATE`, currentName))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	if nextName != nil {
		rec.Name = *nextName
	}
	if dolbyVision != nil {
		rec.DolbyVision = *dolbyVision
	}
	if device != nil {
		rec.Device = *device
	}
	if maxStreams != nil {
		rec.MaxConcurrentStreams = *maxStreams
	}
	if profile != nil {
		// Only Unge <-> Børn: moving between the adult and kids addon would
		// change which catalogue and history an existing address belongs to.
		if !sameAddon(rec.Profile, *profile) {
			return StreamingViewerRecord{}, ErrViewerInvalid
		}
		rec.Profile = *profile
	}
	if expiresAt != nil {
		// A zero time removes the end date; any other time sets it.
		rec.ExpiresAt = nil
		if !expiresAt.IsZero() {
			at := expiresAt.UTC()
			rec.ExpiresAt = &at
		}
	}
	rec.UpdatedAt = now.UTC()
	_, err = tx.Exec(ctx, `
		UPDATE streaming_viewers
		SET name=$2, dolby_vision=$3, device=$4, max_concurrent_streams=$5, updated_at=$6, profile=$7, expires_at=$8
		WHERE id=$1`,
		rec.ID.String(), rec.Name, rec.DolbyVision, rec.Device, rec.MaxConcurrentStreams, rec.UpdatedAt, rec.Profile, utcOrNil(rec.ExpiresAt),
	)
	if isUniqueViolation(err) {
		return StreamingViewerRecord{}, ErrViewerExists
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	detail, _ := json.Marshal(map[string]any{
		"name":                   rec.Name,
		"dolby_vision":           rec.DolbyVision,
		"device":                 rec.Device,
		"max_concurrent_streams": rec.MaxConcurrentStreams,
		"profile":                rec.Profile,
		"expires_at":             rec.ExpiresAt,
	})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.updated','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), rec.ID.String(), detail, rec.UpdatedAt,
	); err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, tx.Commit(ctx)
}

// SetStreamingViewerLanguage saves one person's language preference on Min
// side while keeping their token, name and other settings intact.
func (store *Accounts) SetStreamingViewerLanguage(ctx context.Context, currentName, language string, now time.Time) (StreamingViewerRecord, error) {
	currentName = strings.TrimSpace(currentName)
	if currentName == "" {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if !validLanguage(language) {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	defer tx.Rollback(ctx)
	rec, err := scanStreamingViewer(tx.QueryRow(ctx, `UPDATE streaming_viewers SET language=$2, updated_at=$3 WHERE lower(name)=lower($1) RETURNING `+viewerColumns,
		currentName, language, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	detail, _ := json.Marshal(map[string]string{"language": rec.Language})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.updated','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), rec.ID.String(), detail, rec.UpdatedAt,
	); err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, tx.Commit(ctx)
}

// DeleteStreamingViewer removes one viewer by case-insensitive name.
func (store *Accounts) DeleteStreamingViewer(ctx context.Context, name string, now time.Time) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrViewerNotFound
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var idText, storedName, profile string
	err = tx.QueryRow(ctx, `DELETE FROM streaming_viewers WHERE lower(name)=lower($1) RETURNING id::text, name, profile`, name).Scan(&idText, &storedName, &profile)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrViewerNotFound
	}
	if err != nil {
		return err
	}
	detail, _ := json.Marshal(map[string]string{"name": storedName, "profile": profile})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.deleted','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), idText, detail, now.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
