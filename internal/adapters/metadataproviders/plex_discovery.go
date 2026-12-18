package metadataproviders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

// PlexDiscovery answers title search and discovery from Plex's own metadata
// service when neither Seerr nor a TMDB token is available. Everyone who uses
// Media Manager signs in with Plex, so title search then works without a TMDB
// account. It returns the same TMDB-keyed shapes as Seerr and TMDB: a Plex
// title is only used when Plex names its TMDB id, and an item looked up by
// TMDB id is only used when Plex lists that exact id. English is asked for,
// like the TMDB and Seerr sources, so a title keeps the same catalogue name
// whichever source found it. Original language is not known here.
type PlexDiscovery struct {
	// Token returns the Plex account token of the default Plex connection, or
	// "" when there is none.
	Token func(context.Context) (string, error)
	// HTTP, DiscoverURL and MetadataURL are for tests.
	HTTP        *http.Client
	DiscoverURL string
	MetadataURL string

	mutex       sync.Mutex
	items       map[string]plexCachedItem
	cachedToken string
	tokenAt     time.Time
}

const (
	plexDiscoverURL       = "https://discover.provider.plex.tv"
	plexMetadataURL       = "https://metadata.provider.plex.tv"
	plexDiscoveryLanguage = "en"
	plexItemCacheTTL      = time.Hour
	plexItemCacheMax      = 2000
	plexSearchLimit       = 20
	plexResponseLimit     = 8 << 20
	tmdbImagePrefix       = "https://image.tmdb.org/t/p/original"
)

// ErrPlexDiscoveryUnavailable means no Plex token is available.
var ErrPlexDiscoveryUnavailable = errors.New("Plex metadata is not available")

type plexCachedItem struct {
	item     plexItem
	storedAt time.Time
}

type plexTag struct {
	Tag string `json:"tag"`
}

type plexGUID struct {
	ID string `json:"id"`
}

type plexItem struct {
	RatingKey             string  `json:"ratingKey"`
	Type                  string  `json:"type"`
	Title                 string  `json:"title"`
	OriginalTitle         string  `json:"originalTitle"`
	Summary               string  `json:"summary"`
	Year                  int     `json:"year"`
	Index                 int     `json:"index"`
	OriginallyAvailableAt string  `json:"originallyAvailableAt"`
	Duration              int64   `json:"duration"`
	Thumb                 string  `json:"thumb"`
	Art                   string  `json:"art"`
	Rating                float64 `json:"rating"`
	IsContinuingSeries    *bool   `json:"isContinuingSeries"`
	// PlexGUID ("plex://movie/…") is named so that JSON's case-insensitive
	// matching never puts it into GUIDs.
	PlexGUID string     `json:"guid"`
	GUIDs    []plexGUID `json:"Guid"`
	Genres   []plexTag  `json:"Genre"`
	Networks []plexTag  `json:"Network"`
	// Plex sends capitalised lists next to some lowercase fields ("Rating"
	// next to "rating"). JSON matches keys case-insensitively, so these
	// catch the lists instead of failing the whole answer.
	RatingList  json.RawMessage `json:"Rating"`
	ImageList   json.RawMessage `json:"Image"`
	TitleList   json.RawMessage `json:"Title"`
	TypeList    json.RawMessage `json:"Type"`
	SummaryList json.RawMessage `json:"Summary"`
}

type plexContainer struct {
	MediaContainer struct {
		Metadata      []plexItem `json:"Metadata"`
		SearchResults []struct {
			SearchResult []struct {
				Metadata plexItem `json:"Metadata"`
			} `json:"SearchResult"`
		} `json:"SearchResults"`
	} `json:"MediaContainer"`
}

// MetadataSourceLabel labels identities proven by Plex's metadata service.
func (source *PlexDiscovery) MetadataSourceLabel() string { return "plex_metadata" }

// Configured reports whether a Plex token is available.
func (source *PlexDiscovery) Configured(ctx context.Context) bool {
	token, err := source.token(ctx)
	return err == nil && token != ""
}
