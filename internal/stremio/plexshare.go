package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A Plex server someone shared with the owner's Plex account. The addon lists
// its libraries as catalogs, offers its copies as extra streams, and proxies
// playback so the share's access token never leaves this server. Only the
// token for that one server is used; the owner's plex.tv account token is not.

const (
	shareLookupTTL      = 6 * time.Hour
	shareMissTTL        = time.Hour
	shareListTTL        = 10 * time.Minute
	shareSectionsTTL    = time.Hour
	shareMaxSkip        = 5000
	shareScanPage       = 500
	shareMaxCopies      = 8
	shareUnavailableTTL = 2 * time.Minute
)

var plexPartPath = regexp.MustCompile(`^/library/parts/([0-9]{1,12})/([0-9]{1,14})/[^/]+$`)

type plexShare struct {
	name     string
	base     string
	token    string
	clientID string
	client   *http.Client // metadata requests (bounded timeout)
	stream   *http.Client // playback (no overall timeout)

	mu               sync.Mutex
	sections         []plexSection
	sectAt           time.Time
	lookups          map[string]shareLookup // kind:imdb -> copies
	lists            map[string]shareList   // section key -> ordered imdb items
	plexGUID         map[string]string      // kind:imdb -> plex:// guid seen in catalogs
	unavailableUntil time.Time
}

type plexSection struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"` // movie or show
}

type shareLookup struct {
	keys []plexItem // matched items (movies or shows), one per library copy
	at   time.Time
}

type shareList struct {
	items []map[string]any
	done  bool
	next  int
	at    time.Time
}

type plexItem struct {
	RatingKey    string      `json:"ratingKey"`
	GUID         string      `json:"guid"`
	Type         string      `json:"type"`
	Title        string      `json:"title"`
	Year         int         `json:"year"`
	Summary      string      `json:"summary"`
	Index        int         `json:"index"`
	ParentIndex  int         `json:"parentIndex"`
	SectionTitle string      `json:"librarySectionTitle"`
	Guids        []plexGuid  `json:"Guid"`
	Media        []plexMedia `json:"Media"`
}

type plexGuid struct {
	ID string `json:"id"`
}

type plexMedia struct {
	VideoResolution string     `json:"videoResolution"`
	VideoCodec      string     `json:"videoCodec"`
	AudioCodec      string     `json:"audioCodec"`
	Container       string     `json:"container"`
	Bitrate         int        `json:"bitrate"`
	Parts           []plexPart `json:"Part"`
}

type plexPart struct {
	Key     string       `json:"key"`
	File    string       `json:"file"`
	Size    int64        `json:"size"`
	Streams []plexStream `json:"Stream"`
}

type plexStream struct {
	StreamType   int    `json:"streamType"` // 2 audio, 3 subtitle
	LanguageCode string `json:"languageCode"`
	Language     string `json:"language"`
}

func newPlexShare(cfg config) *plexShare {
	if cfg.PlexShareURL == "" || cfg.PlexShareToken == "" {
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 45 * time.Second
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &plexShare{
		name:     cfg.PlexShareName,
		base:     strings.TrimRight(cfg.PlexShareURL, "/"),
		token:    cfg.PlexShareToken,
		clientID: "media-manager-stremio-addon",
		client:   &http.Client{Timeout: 45 * time.Second, Transport: transport, CheckRedirect: noRedirect},
		stream:   &http.Client{Transport: transport, CheckRedirect: noRedirect},
		lookups:  map[string]shareLookup{},
		lists:    map[string]shareList{},
		plexGUID: map[string]string{},
	}
}

func (p *plexShare) request(ctx context.Context, method, pathAndQuery string, header http.Header) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, p.base+pathAndQuery, nil)
	if err != nil {
		return nil, err
	}
	for key, values := range header {
		request.Header[key] = values
	}
	request.Header.Set("X-Plex-Token", p.token)
	request.Header.Set("X-Plex-Client-Identifier", p.clientID)
	request.Header.Set("X-Plex-Product", "Media Manager Addon")
	request.Header.Set("X-Plex-Device", "Stremio")
	request.Header.Set("X-Plex-Platform", "Generic")
	return request, nil
}

// get decodes MediaContainer from a JSON Plex response.
func (p *plexShare) get(ctx context.Context, pathAndQuery string, into any) error {
	request, err := p.request(ctx, http.MethodGet, pathAndQuery, http.Header{"Accept": {"application/json"}})
	if err != nil {
		return err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return fmt.Errorf("%s is unreachable: %w", p.name, redactErr(err, p.token))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d for %s", p.name, response.StatusCode, strings.SplitN(pathAndQuery, "?", 2)[0])
	}
	var envelope struct {
		MediaContainer json.RawMessage `json:"MediaContainer"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("%s returned invalid JSON: %w", p.name, err)
	}
	return json.Unmarshal(envelope.MediaContainer, into)
}

func redactErr(err error, token string) error {
	if token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
}

func plexKind(kind string) string {
	if kind == "series" {
		return "show"
	}
	return "movie"
}
