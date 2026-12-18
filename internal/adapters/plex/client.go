package plex

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	BaseURL       string
	Token         string
	AllowHTTP     bool
	Timeout       time.Duration
	ResponseLimit int64
}
type Client struct {
	base          *url.URL
	token         string
	http          *http.Client
	responseLimit int64
}

type Section struct {
	Key       string     `xml:"key,attr" json:"key"`
	Title     string     `xml:"title,attr" json:"title"`
	Type      string     `xml:"type,attr" json:"type"`
	Agent     string     `xml:"agent,attr" json:"-"`
	Language  string     `xml:"language,attr" json:"-"`
	Locations []Location `xml:"Location" json:"locations,omitempty"`
}
type Location struct {
	Path string `xml:"path,attr" json:"path"`
}
type Part struct {
	File string `xml:"file,attr"`
}
type Media struct {
	Parts []Part `xml:"Part"`
}
type GUID struct {
	ID string `xml:"id,attr"`
}
type Item struct {
	RatingKey            string  `xml:"ratingKey,attr"`
	GrandparentRatingKey string  `xml:"grandparentRatingKey,attr"`
	Title                string  `xml:"title,attr"`
	GUID                 string  `xml:"guid,attr"`
	Season               string  `xml:"parentIndex,attr"`
	Episode              string  `xml:"index,attr"`
	Type                 string  `xml:"type,attr"`
	AiredAt              string  `xml:"originallyAvailableAt,attr"`
	GUIDs                []GUID  `xml:"Guid"`
	Media                []Media `xml:"Media"`
}
type Expected struct {
	LibraryKey      string
	Title           string
	PlexVisiblePath string
	ProviderGUIDs   []string
}
type ExpectedSeries struct {
	LibraryKey       string
	Title            string
	PlexVisiblePaths []string
	ExpectedEpisodes map[string][]EpisodeLeaf
	ProviderGUIDs    []string
}
type EpisodeLeaf struct {
	Season  uint16
	Episode uint16
}
type Confirmation struct {
	RatingKey    string    `json:"rating_key"`
	Path         string    `json:"path"`
	ProviderGUID string    `json:"provider_guid"`
	ConfirmedAt  time.Time `json:"confirmed_at"`
}

var (
	ErrInvalidConfig    = errors.New("invalid Plex configuration")
	ErrResponseTooLarge = errors.New("Plex response exceeds configured limit")
	ErrNotConfirmed     = errors.New("expected media has not appeared in Plex")
	// ErrIdentityMismatch means Plex shows the exact expected path but under a
	// provider identity other than the verified one. It is still a
	// not-confirmed outcome (errors.Is ErrNotConfirmed), with a precise reason.
	ErrIdentityMismatch = fmt.Errorf("%w: exact path is matched to a different provider identity", ErrNotConfirmed)
)

func New(config Config, transport http.RoundTripper) (*Client, error) {
	base, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || strings.TrimSpace(config.Token) == "" || (base.Scheme != "https" && !(config.AllowHTTP && base.Scheme == "http")) {
		return nil, ErrInvalidConfig
	}
	if config.Timeout <= 0 {
		config.Timeout = 20 * time.Second
	}
	if config.ResponseLimit <= 0 {
		config.ResponseLimit = 16 << 20
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	base.Path = ""
	return &Client{base: base, token: config.Token, http: &http.Client{Transport: transport, Timeout: config.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Plex redirects are disabled") }}, responseLimit: config.ResponseLimit}, nil
}

func (client *Client) Sections(ctx context.Context) ([]Section, error) {
	body, err := client.get(ctx, "/library/sections", nil)
	if err != nil {
		return nil, err
	}
	var document struct {
		Sections []Section `xml:"Directory"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return nil, err
	}
	return document.Sections, nil
}

// Refresh requests the narrowest supported scan. A successful response only
// acknowledges the request; it never completes the Media Manager workflow.
func (client *Client) Refresh(ctx context.Context, libraryKey, plexVisiblePath string) error {
	if !numeric(libraryKey) || !filepath.IsAbs(plexVisiblePath) {
		return ErrInvalidConfig
	}
	_, err := client.get(ctx, "/library/sections/"+libraryKey+"/refresh", url.Values{"path": []string{plexVisiblePath}})
	return err
}
