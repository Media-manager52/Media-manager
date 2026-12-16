package accountstore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/media-manager/media-manager/internal/postgres/dbcore"
)

var (
	ErrViewerExists   = errors.New("a viewer with that name already exists")
	ErrViewerNotFound = errors.New("no viewer with that name")
	ErrViewerInvalid  = errors.New("a viewer needs a name of 1-40 characters and the profile main or kids")
)

// StreamingViewerRecord is one durable personal Stremio/Nuvio viewer row.
// TokenHash is SHA-256(token) for O(1) authentication; TokenCiphertext is the
// AES-256-GCM sealed raw token bound to ID so S17 backups preserve install URLs
// without storing plaintext tokens in PostgreSQL.
type StreamingViewerRecord struct {
	ID                   uuid.UUID
	Name                 string
	Profile              string
	TokenHash            []byte
	TokenCiphertext      []byte
	DolbyVision          string
	Device               string
	Language             string
	MaxConcurrentStreams int
	// ExpiresAt ends a guest pass; nil keeps the address until removed.
	ExpiresAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// StreamingAddonSettings holds durable addon-wide access settings.
type StreamingAddonSettings struct {
	SharedLinksDisabled     bool
	ImportedLegacyViewersAt *time.Time
	UpdatedAt               time.Time
}

const viewerColumns = `id::text,name,profile,token_hash,token_ciphertext,dolby_vision,device,COALESCE(language,''),max_concurrent_streams,created_at,updated_at,expires_at`

func scanStreamingViewer(row dbcore.RowScanner) (StreamingViewerRecord, error) {
	var rec StreamingViewerRecord
	var idText string
	err := row.Scan(
		&idText, &rec.Name, &rec.Profile,
		&rec.TokenHash, &rec.TokenCiphertext,
		&rec.DolbyVision, &rec.Device, &rec.Language, &rec.MaxConcurrentStreams,
		&rec.CreatedAt, &rec.UpdatedAt, &rec.ExpiresAt,
	)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	rec.ID, err = uuid.Parse(idText)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, nil
}

func validViewerName(name string) bool {
	if name == "" || len([]rune(name)) > 40 || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "\n\r\t/\\")
}

func validViewerProfile(profile string) bool {
	return profile == "main" || profile == "teen" || profile == "kids"
}

// sameAddon reports whether two viewer profiles open the same addon: teen
// (Unge) and kids (Børn) both use the kids addon, main its own.
func sameAddon(a, b string) bool {
	return (a == "main") == (b == "main")
}

func utcOrNil(at *time.Time) any {
	if at == nil {
		return nil
	}
	return at.UTC()
}

func validDolbyVision(value string) bool {
	return value == "" || value == "yes" || value == "no"
}

func validDevice(value string) bool {
	return value == "" || value == "4k" || value == "hd" || value == "mobile"
}

func validLanguage(value string) bool {
	return value == "" || value == "danish_audio" || value == "danish_subtitles"
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ListStreamingViewers returns every personal viewer ordered case-insensitively by name.
func (store *Accounts) ListStreamingViewers(ctx context.Context) ([]StreamingViewerRecord, error) {
	rows, err := store.Pool.Query(ctx, `SELECT `+viewerColumns+` FROM streaming_viewers ORDER BY lower(name), created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []StreamingViewerRecord{}
	for rows.Next() {
		rec, err := scanStreamingViewer(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// StreamingViewerByTokenHash looks up one personal viewer in O(1) via its
// unique SHA-256 token hash.
func (store *Accounts) StreamingViewerByTokenHash(ctx context.Context, tokenHash []byte) (StreamingViewerRecord, error) {
	if len(tokenHash) != 32 {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	rec, err := scanStreamingViewer(store.Pool.QueryRow(ctx, `SELECT `+viewerColumns+` FROM streaming_viewers WHERE token_hash=$1`, tokenHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	return rec, err
}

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

// RotateStreamingViewerToken gives a person a new address: the old token
// stops working at once, the person's id, settings and history stay.
func (store *Accounts) RotateStreamingViewerToken(ctx context.Context, id uuid.UUID, tokenHash, tokenCiphertext []byte, now time.Time) (StreamingViewerRecord, error) {
	if len(tokenHash) != 32 || len(tokenCiphertext) < 29 || len(tokenCiphertext) > 4096 {
		return StreamingViewerRecord{}, ErrViewerInvalid
	}
	tx, err := store.Pool.Begin(ctx)
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	defer tx.Rollback(ctx)
	rec, err := scanStreamingViewer(tx.QueryRow(ctx, `UPDATE streaming_viewers SET token_hash=$2, token_ciphertext=$3, updated_at=$4 WHERE id=$1 RETURNING `+viewerColumns,
		id.String(), tokenHash, tokenCiphertext, now.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return StreamingViewerRecord{}, ErrViewerNotFound
	}
	if err != nil {
		return StreamingViewerRecord{}, err
	}
	detail, _ := json.Marshal(map[string]string{"name": rec.Name})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_events(id,actor,action,aggregate_type,aggregate_id,detail,occurred_at)
		VALUES($1,'owner','streaming_viewer.token_rotated','streaming_viewer',$2,$3,$4)`,
		uuid.NewV7().String(), rec.ID.String(), detail, now.UTC(),
	); err != nil {
		return StreamingViewerRecord{}, err
	}
	return rec, tx.Commit(ctx)
}
