package stremio

import (
	"encoding/json"
	"time"
)

type identity struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
	State     string `json:"state"`
	Source    string `json:"source"`
}

type metadataCompany struct {
	Name string `json:"name"`
}
type metadataRating struct {
	Source     string  `json:"source"`
	Value      float64 `json:"value"`
	Votes      int     `json:"votes"`
	Provenance string  `json:"provenance"`
}
type mediaMetadata struct {
	Overview         string            `json:"overview"`
	PosterURL        string            `json:"poster_url"`
	Genres           []string          `json:"genres"`
	Keywords         []string          `json:"keywords"`
	Countries        []string          `json:"countries"`
	Networks         []metadataCompany `json:"networks"`
	Companies        []metadataCompany `json:"companies"`
	OriginalLanguage string            `json:"original_language"`
	ReleaseDate      string            `json:"release_date"`
	RuntimeMinutes   int               `json:"runtime_minutes"`
	Certification    string            `json:"certification"`
	Status           string            `json:"status"`
	Ratings          []metadataRating  `json:"ratings"`
}

type mediaItem struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	Title         string         `json:"title"`
	Year          int            `json:"year"`
	Identities    []identity     `json:"identities"`
	Metadata      *mediaMetadata `json:"metadata"`
	PlayableFiles int            `json:"playable_files"`
	CreatedAt     time.Time      `json:"created_at"`
}

func (item mediaItem) identity(namespace string) string {
	for _, id := range item.Identities {
		if id.Namespace == namespace && id.State == "verified" {
			return id.Value
		}
	}
	return ""
}

type qualityFacts struct {
	Container         string   `json:"container"`
	Resolution        string   `json:"resolution"`
	VideoCodec        string   `json:"video_codec"`
	AudioCodecs       []string `json:"audio_codecs"`
	AudioLanguages    []string `json:"audio_languages"`
	SubtitleLanguages []string `json:"subtitle_languages"`
}

type managedFile struct {
	ID                   string               `json:"id"`
	MediaID              string               `json:"media_id"`
	MediaKind            string               `json:"media_kind"`
	Title                string               `json:"title"`
	DestinationRelative  string               `json:"destination_relative"`
	SourceRelative       string               `json:"source_relative"`
	State                string               `json:"state"`
	Variant              string               `json:"variant"`
	Origin               string               `json:"origin"`
	QualityProfile       string               `json:"quality_profile"`
	SourceSizeBytes      int64                `json:"source_size_bytes"`
	QualityEvidence      *fileQualityEvidence `json:"quality_evidence"`
	QualityEvidenceState string               `json:"quality_evidence_state"`
}

type workflow struct {
	ID              string  `json:"id"`
	Variant         string  `json:"variant"`
	State           string  `json:"state"`
	AttentionDetail string  `json:"attention_detail"`
	TerminalAt      *string `json:"terminal_at"`
}

type seasonSummary struct {
	Number        int    `json:"number"`
	State         string `json:"state"`
	WorkflowState string `json:"workflow_state"`
	WaitingReason string `json:"waiting_reason"`
}

type mediaDetail struct {
	Media     mediaItem       `json:"media"`
	Workflows []workflow      `json:"workflows"`
	Seasons   []seasonSummary `json:"seasons"`
	Files     []managedFile   `json:"files"`
}

type discoveryEpisode struct {
	Number     int    `json:"number"`
	ProviderID string `json:"provider_id"`
	Title      string `json:"title"`
	AirDate    string `json:"air_date"`
}

type discoveryDetail struct {
	Kind       string          `json:"kind"`
	Title      string          `json:"title"`
	Year       int             `json:"year"`
	TMDBID     int64           `json:"tmdb_id"`
	Identities []identity      `json:"identities"`
	Metadata   json.RawMessage `json:"metadata"`
	Season     *struct {
		Number   int                `json:"number"`
		Episodes []discoveryEpisode `json:"episodes"`
	} `json:"season"`
}

type discoveryResult struct {
	ID        int64  `json:"id"`
	MediaType string `json:"mediaType"`
}
