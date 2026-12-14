package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LibraryBackend reads active library items directly from PostgreSQL when
// wired by cmd/media-manager, avoiding paginated in-process HTTP loops.
// When nil, mediaManager falls back to paging GET /api/v1/media over HTTP.
type LibraryBackend interface {
	LoadLibrary(ctx context.Context) ([]LibraryItem, error)
	LookupByIMDb(ctx context.Context, kind, imdb string) (LibraryItem, bool, error)
}

type LibraryIdentity struct {
	Namespace string
	Value     string
	State     string
	Source    string
}

type LibraryCompany struct {
	Name string
}

type LibraryRating struct {
	Source     string
	Value      float64
	Votes      int
	Provenance string
}

type LibraryMetadata struct {
	Overview         string
	PosterURL        string
	Genres           []string
	Keywords         []string
	Countries        []string
	Networks         []LibraryCompany
	Companies        []LibraryCompany
	OriginalLanguage string
	ReleaseDate      string
	RuntimeMinutes   int
	Certification    string
	Status           string
	Ratings          []LibraryRating
}

type LibraryItem struct {
	ID            string
	Kind          string
	Title         string
	Year          int
	Identities    []LibraryIdentity
	Metadata      *LibraryMetadata
	PlayableFiles int
	CreatedAt     time.Time
}

func mediaItemFromLibrary(item LibraryItem) mediaItem {
	ids := make([]identity, len(item.Identities))
	for i, id := range item.Identities {
		ids[i] = identity(id)
	}
	var meta *mediaMetadata
	if item.Metadata != nil {
		m := item.Metadata
		nets := make([]metadataCompany, len(m.Networks))
		for i, n := range m.Networks {
			nets[i] = metadataCompany(n)
		}
		comps := make([]metadataCompany, len(m.Companies))
		for i, c := range m.Companies {
			comps[i] = metadataCompany(c)
		}
		ratings := make([]metadataRating, len(m.Ratings))
		for i, r := range m.Ratings {
			ratings[i] = metadataRating(r)
		}
		meta = &mediaMetadata{
			Overview:         m.Overview,
			PosterURL:        m.PosterURL,
			Genres:           m.Genres,
			Keywords:         m.Keywords,
			Countries:        m.Countries,
			Networks:         nets,
			Companies:        comps,
			OriginalLanguage: m.OriginalLanguage,
			ReleaseDate:      m.ReleaseDate,
			RuntimeMinutes:   m.RuntimeMinutes,
			Certification:    m.Certification,
			Status:           m.Status,
			Ratings:          ratings,
		}
	}
	return mediaItem{
		ID:            item.ID,
		Kind:          item.Kind,
		Title:         item.Title,
		Year:          item.Year,
		Identities:    ids,
		Metadata:      meta,
		PlayableFiles: item.PlayableFiles,
		CreatedAt:     item.CreatedAt,
	}
}

// mediaManager is a narrow client for the owner API. It only uses the read
// models plus the two create endpoints the owner UI uses to add media.
type mediaManager struct {
	base           string
	token          string
	client         *http.Client
	libraryBackend LibraryBackend

	mu         sync.Mutex
	library    *libraryIndex
	libraryAt  time.Time
	refreshing bool
	// loading lets one first read run while others wait for it.
	loading sync.Mutex
	ttl     time.Duration
}

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (err *apiError) Error() string {
	if err.Message != "" {
		return fmt.Sprintf("Media Manager returned HTTP %d: %s", err.Status, err.Message)
	}
	return fmt.Sprintf("Media Manager returned HTTP %d", err.Status)
}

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

type libraryIndex struct {
	items  []mediaItem
	byIMDb map[string]mediaItem
}

func newMediaManager(base, token string, client *http.Client) *mediaManager {
	return &mediaManager{base: strings.TrimRight(base, "/"), token: token, client: client, ttl: 5 * time.Minute}
}

func (mm *mediaManager) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, mm.base+path, reader)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+mm.token)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := mm.client.Do(request)
	if err != nil {
		return fmt.Errorf("Media Manager is unreachable: %w", err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return err
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		failure := &apiError{Status: response.StatusCode}
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(payload, &envelope) == nil {
			failure.Code, failure.Message = envelope.Error.Code, envelope.Error.Message
		}
		return failure
	}
	if out == nil {
		return nil
	}
	envelope := struct {
		Data any `json:"data"`
	}{Data: out}
	return json.Unmarshal(payload, &envelope)
}

// Library returns every media item with a cached, paged read of /api/v1/media.
// Library returns the whole library, indexed by IMDb id. Reading it takes
// seconds (thousands of titles, 200 per page), so only the very first read
// waits for it: after that an index older than the TTL is still answered at
// once while one background read replaces it.
func (mm *mediaManager) Library(ctx context.Context) (*libraryIndex, error) {
	mm.mu.Lock()
	library := mm.library
	if library != nil {
		if time.Since(mm.libraryAt) >= mm.ttl && !mm.refreshing {
			mm.refreshing = true
			go mm.refreshLibrary()
		}
		mm.mu.Unlock()
		return library, nil
	}
	mm.mu.Unlock()
	mm.loading.Lock()
	defer mm.loading.Unlock()
	mm.mu.Lock()
	library = mm.library
	mm.mu.Unlock()
	if library != nil {
		return library, nil
	}
	index, err := mm.readLibrary(ctx)
	if err != nil {
		return nil, err
	}
	mm.mu.Lock()
	mm.library, mm.libraryAt = index, time.Now()
	mm.mu.Unlock()
	return index, nil
}

// refreshLibrary replaces a stale index; on failure the last good one stays
// and the next request tries again.
func (mm *mediaManager) refreshLibrary() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	index, err := mm.readLibrary(ctx)
	mm.mu.Lock()
	defer mm.mu.Unlock()
	mm.refreshing = false
	if err != nil {
		logf("library refresh: %v", err)
		return
	}
	mm.library, mm.libraryAt = index, time.Now()
}

func (mm *mediaManager) readLibrary(ctx context.Context) (*libraryIndex, error) {
	if mm.libraryBackend != nil {
		items, err := mm.libraryBackend.LoadLibrary(ctx)
		if err != nil {
			return nil, err
		}
		index := &libraryIndex{items: make([]mediaItem, 0, len(items)), byIMDb: make(map[string]mediaItem, len(items))}
		for _, raw := range items {
			item := mediaItemFromLibrary(raw)
			index.items = append(index.items, item)
			if imdb := item.identity("imdb"); imdb != "" {
				index.byIMDb[imdb] = item
			}
		}
		return index, nil
	}
	const pageSize, maxPages = 200, 100
	index := &libraryIndex{byIMDb: map[string]mediaItem{}}
	for page := 0; page < maxPages; page++ {
		var items []mediaItem
		path := "/api/v1/media?limit=" + strconv.Itoa(pageSize) + "&offset=" + strconv.Itoa(page*pageSize)
		if err := mm.do(ctx, http.MethodGet, path, nil, &items); err != nil {
			return nil, err
		}
		for _, item := range items {
			index.items = append(index.items, item)
			if imdb := item.identity("imdb"); imdb != "" {
				index.byIMDb[imdb] = item
			}
		}
		if len(items) < pageSize {
			break
		}
	}
	return index, nil
}

func (mm *mediaManager) InvalidateLibrary() {
	mm.mu.Lock()
	mm.library = nil
	mm.mu.Unlock()
}

// Lookup reads the exact verified identity instead of paging through the
// entire library on the playback critical path.
func (mm *mediaManager) Lookup(ctx context.Context, kind, imdb string) (mediaItem, bool, error) {
	if mm.libraryBackend != nil {
		raw, found, err := mm.libraryBackend.LookupByIMDb(ctx, kind, imdb)
		if err != nil || !found {
			return mediaItem{}, false, err
		}
		item := mediaItemFromLibrary(raw)
		if item.Kind == kind && item.identity("imdb") == imdb {
			return item, true, nil
		}
		return mediaItem{}, false, nil
	}
	var items []mediaItem
	err := mm.do(ctx, http.MethodGet, "/api/v1/media?kind="+url.QueryEscape(kind)+"&imdb_id="+url.QueryEscape(imdb)+"&limit=1&offset=0", nil, &items)
	for _, item := range items {
		if item.Kind == kind && item.identity("imdb") == imdb {
			return item, true, err
		}
	}
	return mediaItem{}, false, err
}

func (mm *mediaManager) Detail(ctx context.Context, mediaID string) (mediaDetail, error) {
	var detail mediaDetail
	err := mm.do(ctx, http.MethodGet, "/api/v1/media/"+url.PathEscape(mediaID)+"/detail", nil, &detail)
	return detail, err
}

func (mm *mediaManager) File(ctx context.Context, fileID string) (managedFile, error) {
	var file managedFile
	err := mm.do(ctx, http.MethodGet, "/api/v1/files/"+url.PathEscape(fileID), nil, &file)
	return file, err
}

// Discovery loads verified TMDB metadata (through Seerr) and, for a series, the
// exact episode snapshot of one season.
func (mm *mediaManager) Discovery(ctx context.Context, kind string, tmdbID int64, season int) (discoveryDetail, error) {
	path := "/api/v1/discovery/" + discoveryKind(kind) + "/" + strconv.FormatInt(tmdbID, 10)
	if kind == "series" {
		path += "?season=" + strconv.Itoa(season)
	}
	var detail discoveryDetail
	err := mm.do(ctx, http.MethodGet, path, nil, &detail)
	return detail, err
}

func (mm *mediaManager) Search(ctx context.Context, query string) ([]discoveryResult, error) {
	var page struct {
		Results []discoveryResult `json:"results"`
	}
	err := mm.do(ctx, http.MethodGet, "/api/v1/discovery/search?query="+url.QueryEscape(query)+"&page=1", nil, &page)
	return page.Results, err
}

func (mm *mediaManager) CreateMedia(ctx context.Context, input map[string]any) error {
	defer mm.InvalidateLibrary()
	return mm.do(ctx, http.MethodPost, "/api/v1/media", input, nil)
}

func (mm *mediaManager) CreateWorkflow(ctx context.Context, mediaID string, input map[string]any) error {
	defer mm.InvalidateLibrary()
	return mm.do(ctx, http.MethodPost, "/api/v1/media/"+url.PathEscape(mediaID)+"/workflows", input, nil)
}

func discoveryKind(kind string) string {
	if kind == "series" {
		return "tv"
	}
	return "movie"
}

func isNotFound(err error) bool {
	var failure *apiError
	return errors.As(err, &failure) && failure.Status == http.StatusNotFound
}

// File evidence is either inspected MediaInfo or an older release-fact array.
// A fallback array must not make the whole library response undecodable.
type fileQualityEvidence struct {
	Facts     qualityFacts `json:"facts"`
	Inspected bool         `json:"-"`
}

func (e *fileQualityEvidence) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '[' {
		var facts []releaseFact
		if err := json.Unmarshal(raw, &facts); err != nil {
			return err
		}
		for _, f := range facts {
			if f.State != "observed" && f.State != "inferred" {
				continue
			}
			switch f.Name {
			case "resolution":
				if len(f.Values) > 0 {
					e.Facts.Resolution = f.Values[0]
				}
			case "video_codec":
				if len(f.Values) > 0 {
					e.Facts.VideoCodec = f.Values[0]
				}
			case "audio_codec":
				e.Facts.AudioCodecs = f.Values
			case "audio_languages":
				e.Facts.AudioLanguages = f.Values
			case "subtitle_languages":
				e.Facts.SubtitleLanguages = f.Values
			}
		}
		return nil
	}
	type plain fileQualityEvidence
	if err := json.Unmarshal(raw, (*plain)(e)); err != nil {
		return err
	}
	var object map[string]json.RawMessage
	_ = json.Unmarshal(raw, &object)
	_, e.Inspected = object["subtitle_tracks"]
	return nil
}
