package accountstore

import (
	"errors"
	"strings"
	"time"
	"uuid"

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
