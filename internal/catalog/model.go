package catalog

import (
	"errors"
	"regexp"
	"time"
	"uuid"
)

type MediaKind string

const (
	KindMovie  MediaKind = "movie"
	KindSeries MediaKind = "series"
)

type IdentityState string

const (
	IdentityVerified       IdentityState = "verified"
	IdentityUnverified     IdentityState = "unverified"
	IdentityNeedsAttention IdentityState = "needs_attention"
)

type ExternalIdentity struct {
	Namespace string        `json:"namespace"`
	Value     string        `json:"value"`
	State     IdentityState `json:"state"`
	Source    string        `json:"source"`
}

type MetadataAlias struct {
	Name     string `json:"name"`
	Language string `json:"language,omitempty"`
	Source   string `json:"source"`
}

type MetadataNetwork struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Source  string `json:"source"`
}

type MetadataSource struct {
	Provider   string `json:"provider"`
	ProviderID string `json:"provider_id,omitempty"`
	URL        string `json:"url,omitempty"`
	Role       string `json:"role"`
}

type MetadataRating struct {
	Source     string  `json:"source"`
	Value      float64 `json:"value"`
	Votes      int64   `json:"votes"`
	Provenance string  `json:"provenance,omitempty"`
}

type MetadataCompany struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Source  string `json:"source"`
}

type MetadataCredit struct {
	Name       string `json:"name"`
	Role       string `json:"role"`
	Character  string `json:"character,omitempty"`
	ProfileURL string `json:"profile_url,omitempty"`
	Source     string `json:"source"`
}

type MetadataEvent struct {
	Type          string   `json:"type"`
	Date          string   `json:"date"`
	SeasonNumber  *uint16  `json:"season_number,omitempty"`
	EpisodeNumber *uint16  `json:"episode_number,omitempty"`
	Country       string   `json:"country,omitempty"`
	Network       string   `json:"network,omitempty"`
	Confidence    float64  `json:"confidence,omitempty"`
	DateConflict  bool     `json:"date_conflict"`
	Sources       []string `json:"sources"`
}

type MediaMetadata struct {
	OriginalTitle    string            `json:"original_title,omitempty"`
	Overview         string            `json:"overview,omitempty"`
	Tagline          string            `json:"tagline,omitempty"`
	OriginalLanguage string            `json:"original_language,omitempty"`
	Format           string            `json:"format,omitempty"`
	Status           string            `json:"status,omitempty"`
	ReleaseDate      string            `json:"release_date,omitempty"`
	EndDate          string            `json:"end_date,omitempty"`
	Certification    string            `json:"certification,omitempty"`
	RuntimeMinutes   *uint16           `json:"runtime_minutes,omitempty"`
	SeasonCount      *uint16           `json:"season_count,omitempty"`
	EpisodeCount     *uint32           `json:"episode_count,omitempty"`
	PosterURL        string            `json:"poster_url,omitempty"`
	BackdropURL      string            `json:"backdrop_url,omitempty"`
	Genres           []string          `json:"genres"`
	Keywords         []string          `json:"keywords"`
	Countries        []string          `json:"countries"`
	Networks         []MetadataNetwork `json:"networks"`
	Companies        []MetadataCompany `json:"companies"`
	Credits          []MetadataCredit  `json:"credits"`
	Aliases          []MetadataAlias   `json:"aliases"`
	Sources          []MetadataSource  `json:"sources"`
	Ratings          []MetadataRating  `json:"ratings"`
	Events           []MetadataEvent   `json:"events"`
	ObservedAt       time.Time         `json:"observed_at"`
}

type MediaItem struct {
	ID            uuid.UUID          `json:"id"`
	Kind          MediaKind          `json:"kind"`
	Title         string             `json:"title"`
	Year          *uint16            `json:"year,omitempty"`
	Identities    []ExternalIdentity `json:"identities"`
	Metadata      *MediaMetadata     `json:"metadata,omitempty"`
	PlayableFiles int                `json:"playable_files,omitempty"`
	Revision      uint64             `json:"revision"`
	CreatedAt     time.Time          `json:"created_at"`
	UpdatedAt     time.Time          `json:"updated_at"`
}

var (
	ErrInvalidMediaKind  = errors.New("invalid media kind")
	ErrTitleRequired     = errors.New("title is required")
	ErrInvalidYear       = errors.New("year is outside the supported range")
	ErrIdentityConflict  = errors.New("conflicting external identities")
	ErrInvalidIdentity   = errors.New("external identity has an invalid value")
	ErrInvalidMetadata   = errors.New("media metadata is invalid")
	numericProviderID    = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	imdbProviderID       = regexp.MustCompile(`^tt[0-9]{7,12}$`)
	metadataProviderName = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
)
