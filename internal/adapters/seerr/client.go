package seerr

import (
	"net/http"
	"net/url"
	"time"
)

type Config struct {
	BaseURL       string
	APIKey        string
	AllowHTTP     bool
	Timeout       time.Duration
	ResponseLimit int64
}
type Client struct {
	base          *url.URL
	apiKey        string
	http          *http.Client
	responseLimit int64
}

type Identity struct {
	Namespace string `json:"namespace"`
	Value     string `json:"value"`
}
type Media struct {
	ID        int64  `json:"id"`
	TMDBID    *int64 `json:"tmdbId"`
	TVDBID    *int64 `json:"tvdbId"`
	IMDbID    string `json:"imdbId"`
	MediaType string `json:"mediaType"`
	Status    int    `json:"status"`
	// Status4K is the media's 4K availability, kept apart from Status.
	Status4K int `json:"status4k,omitempty"`
}
type Season struct {
	ID           int64 `json:"id"`
	SeasonNumber int16 `json:"seasonNumber"`
	Status       int   `json:"status"`
}
type MediaStatus string

const (
	MediaStatusAvailable MediaStatus = "available"
	MediaStatusPartial   MediaStatus = "partial"
)

type statusSeason struct {
	SeasonNumber int16 `json:"seasonNumber"`
}
type statusRequest struct {
	Seasons []statusSeason `json:"seasons,omitempty"`
	// Is4K sets the media's 4K status instead of its standard status.
	Is4K bool `json:"is4k,omitempty"`
}
type RequestedBy struct {
	DisplayName string `json:"displayName"`
}
type Request struct {
	ID          int64        `json:"id"`
	Status      int          `json:"status"`
	Type        string       `json:"type"`
	Is4K        bool         `json:"is4k"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	Media       Media        `json:"media"`
	Seasons     []Season     `json:"seasons"`
	RequestedBy *RequestedBy `json:"requestedBy"`
	// Routing chosen in Seerr from the service the request was made against.
	// Seerr returns serverId, profileId, and rootFolder for approved requests.
	// omitempty keeps the request payload hash identical to before these fields
	// existed (the hash excludes routing provenance).
	ServerID   int    `json:"serverId,omitempty"`
	ProfileID  int    `json:"profileId,omitempty"`
	RootFolder string `json:"rootFolder,omitempty"`
}
type ExternalIDs struct {
	IMDbID string `json:"imdbId"`
	TVDBID *int64 `json:"tvdbId"`
}
type Genre struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type Country struct {
	Code string `json:"iso_3166_1"`
	Name string `json:"name"`
}
type Network struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	OriginCountry string `json:"originCountry"`
}
type Metadata struct {
	ID                  int64       `json:"id"`
	Title               string      `json:"title"`
	Name                string      `json:"name"`
	OriginalTitle       string      `json:"originalTitle"`
	OriginalName        string      `json:"originalName"`
	Overview            string      `json:"overview"`
	OriginalLanguage    string      `json:"originalLanguage"`
	ReleaseDate         string      `json:"releaseDate"`
	FirstAirDate        string      `json:"firstAirDate"`
	Status              string      `json:"status"`
	Runtime             *uint16     `json:"runtime"`
	EpisodeRunTime      []uint16    `json:"episodeRunTime"`
	PosterPath          string      `json:"posterPath"`
	BackdropPath        string      `json:"backdropPath"`
	VoteAverage         float64     `json:"voteAverage"`
	VoteCount           int64       `json:"voteCount"`
	Genres              []Genre     `json:"genres"`
	ProductionCountries []Country   `json:"productionCountries"`
	OriginCountry       []string    `json:"originCountry"`
	Networks            []Network   `json:"networks"`
	ExternalIDs         ExternalIDs `json:"externalIds"`
	// Seasons lists the seasons TMDB knows for a series. Seerr answers HTTP
	// 500 for a season outside this list.
	Seasons []SeasonSummary `json:"seasons"`
}

type SeasonSummary struct {
	SeasonNumber int `json:"seasonNumber"`
}

type EpisodeMetadata struct {
	ID            int64  `json:"id"`
	EpisodeNumber int16  `json:"episodeNumber"`
	Name          string `json:"name"`
	AirDate       string `json:"airDate"`
}
type SeasonMetadata struct {
	ID           int64             `json:"id"`
	SeasonNumber int16             `json:"seasonNumber"`
	Episodes     []EpisodeMetadata `json:"episodes"`
}
type SearchResult struct {
	ID           int64  `json:"id"`
	MediaType    string `json:"mediaType"`
	Title        string `json:"title"`
	Name         string `json:"name"`
	ReleaseDate  string `json:"releaseDate"`
	FirstAirDate string `json:"firstAirDate"`
	Overview     string `json:"overview"`
	PosterPath   string `json:"posterPath"`
}
type SearchPage struct {
	Page         int            `json:"page"`
	TotalPages   int            `json:"totalPages"`
	TotalResults int            `json:"totalResults"`
	Results      []SearchResult `json:"results"`
}
