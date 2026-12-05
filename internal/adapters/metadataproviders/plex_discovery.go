package metadataproviders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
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

// token reads the Plex token at most every 15 seconds, like TMDBSource, so a
// Plex sign-in takes effect without a restart.
func (source *PlexDiscovery) token(ctx context.Context) (string, error) {
	if source == nil || source.Token == nil {
		return "", ErrPlexDiscoveryUnavailable
	}
	source.mutex.Lock()
	defer source.mutex.Unlock()
	if source.tokenAt.IsZero() || time.Since(source.tokenAt) >= tmdbSourceRefreshInterval {
		token, err := source.Token(ctx)
		if err != nil && source.cachedToken != "" {
			// Keep the last good token through a transient read failure.
			token, err = source.cachedToken, nil
		}
		if err == nil {
			source.cachedToken, source.tokenAt = strings.TrimSpace(token), time.Now()
		}
	}
	if source.cachedToken == "" {
		return "", ErrPlexDiscoveryUnavailable
	}
	return source.cachedToken, nil
}

var defaultPlexDiscoveryHTTPClient = &http.Client{
	Timeout: 20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func (source *PlexDiscovery) get(ctx context.Context, base, path string, values url.Values, target any) error {
	token, err := source.token(ctx)
	if err != nil {
		return err
	}
	if values == nil {
		values = url.Values{}
	}
	values.Set("X-Plex-Language", plexDiscoveryLanguage)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path+"?"+values.Encode(), nil)
	if err != nil {
		return ErrProviderUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Plex-Token", token)
	request.Header.Set("X-Plex-Product", "Media Manager")
	request.Header.Set("X-Plex-Client-Identifier", "media-manager")
	client := source.HTTP
	if client == nil {
		client = defaultPlexDiscoveryHTTPClient
	}
	response, err := client.Do(request)
	if err != nil {
		return ErrProviderUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ErrProviderUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, plexResponseLimit+1))
	if err != nil {
		return ErrProviderUnavailable
	}
	if len(body) > plexResponseLimit {
		return ErrResponseTooLarge
	}
	if err := json.Unmarshal(body, target); err != nil {
		return ErrProviderUnavailable
	}
	return nil
}

func (source *PlexDiscovery) discoverURL() string {
	if source.DiscoverURL != "" {
		return source.DiscoverURL
	}
	return plexDiscoverURL
}

func (source *PlexDiscovery) metadataURL() string {
	if source.MetadataURL != "" {
		return source.MetadataURL
	}
	return plexMetadataURL
}

// item reads one title, season or episode by its Plex rating key, cached.
func (source *PlexDiscovery) item(ctx context.Context, ratingKey string) (plexItem, error) {
	if ratingKey == "" || strings.ContainsAny(ratingKey, "/?#") {
		return plexItem{}, ErrIdentityUnavailable
	}
	source.mutex.Lock()
	cached, ok := source.items[ratingKey]
	source.mutex.Unlock()
	if ok && time.Since(cached.storedAt) < plexItemCacheTTL {
		return cached.item, nil
	}
	var payload plexContainer
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/"+url.PathEscape(ratingKey), nil, &payload); err != nil {
		return plexItem{}, err
	}
	if len(payload.MediaContainer.Metadata) == 0 {
		return plexItem{}, ErrIdentityUnavailable
	}
	item := payload.MediaContainer.Metadata[0]
	source.mutex.Lock()
	if source.items == nil || len(source.items) >= plexItemCacheMax {
		source.items = map[string]plexCachedItem{}
	}
	source.items[ratingKey] = plexCachedItem{item: item, storedAt: time.Now()}
	source.mutex.Unlock()
	return item, nil
}

func (source *PlexDiscovery) children(ctx context.Context, ratingKey string) ([]plexItem, error) {
	if ratingKey == "" || strings.ContainsAny(ratingKey, "/?#") {
		return nil, ErrIdentityUnavailable
	}
	var payload plexContainer
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/"+url.PathEscape(ratingKey)+"/children", nil, &payload); err != nil {
		return nil, err
	}
	return payload.MediaContainer.Metadata, nil
}

// guid returns the value of a namespace ("tmdb", "imdb", "tvdb") in Plex's
// external ids, or "".
func (item plexItem) guid(namespace string) string {
	prefix := namespace + "://"
	for _, guid := range item.GUIDs {
		if strings.HasPrefix(guid.ID, prefix) {
			return strings.TrimPrefix(guid.ID, prefix)
		}
	}
	return ""
}

func (item plexItem) tmdbID() int64 {
	id, err := strconv.ParseInt(item.guid("tmdb"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// tmdbImagePath turns a TMDB image URL into the path TMDB and Seerr return;
// other image hosts are not shown, so they are dropped.
func tmdbImagePath(value string) string {
	if !strings.HasPrefix(value, tmdbImagePrefix+"/") {
		return ""
	}
	return strings.TrimPrefix(value, tmdbImagePrefix)
}

// displayTitle is the title without the year Plex adds to tell same-named
// titles apart ("Seaside Hotel (2013)"): TMDB's title has no year, and the
// title is used to search for releases.
func (item plexItem) displayTitle() string {
	title := strings.TrimSpace(item.Title)
	years := []string{}
	if item.Year > 0 {
		years = append(years, strconv.Itoa(item.Year))
	}
	if len(item.OriginallyAvailableAt) >= 4 {
		years = append(years, item.OriginallyAvailableAt[:4])
	}
	for _, year := range years {
		if trimmed := strings.TrimSuffix(title, " ("+year+")"); trimmed != title && strings.TrimSpace(trimmed) != "" {
			return strings.TrimSpace(trimmed)
		}
	}
	return title
}

func plexMediaType(item plexItem) string {
	switch item.Type {
	case "movie":
		return "movie"
	case "show":
		return "tv"
	}
	return ""
}

// Search finds movies and series. Plex answers one page; later pages are empty.
func (source *PlexDiscovery) Search(ctx context.Context, query string, page int) (seerr.SearchPage, error) {
	query = strings.TrimSpace(query)
	if page > 1 || query == "" {
		return seerr.SearchPage{Page: page, TotalPages: 1, Results: []seerr.SearchResult{}}, nil
	}
	var payload plexContainer
	values := url.Values{"query": {query}, "limit": {strconv.Itoa(plexSearchLimit)}, "searchTypes": {"movies,tv"}, "searchProviders": {"discover"}, "includeMetadata": {"1"}}
	if err := source.get(ctx, source.discoverURL(), "/library/search", values, &payload); err != nil {
		return seerr.SearchPage{}, err
	}
	var found []plexItem
	for _, group := range payload.MediaContainer.SearchResults {
		for _, result := range group.SearchResult {
			if plexMediaType(result.Metadata) != "" && len(found) < plexSearchLimit {
				found = append(found, result.Metadata)
			}
		}
	}
	// Search results carry no external ids, so each title is read once (in
	// parallel, cached) to learn its TMDB id. A title without one is left out.
	details := make([]plexItem, len(found))
	var wait sync.WaitGroup
	limit := make(chan struct{}, 6)
	for index := range found {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			if item, err := source.item(ctx, found[index].RatingKey); err == nil {
				details[index] = item
			}
		}(index)
	}
	wait.Wait()
	results := []seerr.SearchResult{}
	seen := map[string]bool{}
	for index, item := range details {
		id := item.tmdbID()
		mediaType := plexMediaType(found[index])
		key := mediaType + ":" + strconv.FormatInt(id, 10)
		if id == 0 || seen[key] {
			continue
		}
		seen[key] = true
		result := seerr.SearchResult{ID: id, MediaType: mediaType, Overview: item.Summary, PosterPath: tmdbImagePath(item.Thumb)}
		if mediaType == "tv" {
			result.Name, result.FirstAirDate = item.displayTitle(), item.OriginallyAvailableAt
		} else {
			result.Title, result.ReleaseDate = item.displayTitle(), item.OriginallyAvailableAt
		}
		results = append(results, result)
	}
	return seerr.SearchPage{Page: 1, TotalPages: 1, TotalResults: len(results), Results: results}, nil
}

// match finds the Plex title for a TMDB id and proves it lists that id.
func (source *PlexDiscovery) match(ctx context.Context, mediaType string, tmdbID int64) (plexItem, error) {
	plexType := "1"
	if mediaType == "tv" {
		plexType = "2"
	} else if mediaType != "movie" {
		return plexItem{}, ErrIdentityUnavailable
	}
	if tmdbID <= 0 {
		return plexItem{}, ErrIdentityUnavailable
	}
	var payload plexContainer
	values := url.Values{"type": {plexType}, "guid": {"tmdb://" + strconv.FormatInt(tmdbID, 10)}}
	if err := source.get(ctx, source.metadataURL(), "/library/metadata/matches", values, &payload); err != nil {
		return plexItem{}, err
	}
	for _, candidate := range payload.MediaContainer.Metadata {
		if plexMediaType(candidate) != mediaType {
			continue
		}
		item, err := source.item(ctx, candidate.RatingKey)
		if err != nil {
			return plexItem{}, err
		}
		if item.tmdbID() == tmdbID {
			return item, nil
		}
	}
	return plexItem{}, ErrIdentityUnavailable
}

// Metadata describes one movie ("movie") or series ("tv") by TMDB id.
func (source *PlexDiscovery) Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error) {
	item, err := source.match(ctx, mediaType, tmdbID)
	if err != nil {
		return seerr.Metadata{}, err
	}
	value := seerr.Metadata{ID: tmdbID, Overview: item.Summary, PosterPath: tmdbImagePath(item.Thumb), BackdropPath: tmdbImagePath(item.Art), VoteAverage: item.Rating, Genres: []seerr.Genre{}, Networks: []seerr.Network{}}
	value.ExternalIDs.IMDbID = item.guid("imdb")
	if tvdb, parseErr := strconv.ParseInt(item.guid("tvdb"), 10, 64); parseErr == nil && tvdb > 0 {
		value.ExternalIDs.TVDBID = &tvdb
	}
	for _, genre := range item.Genres {
		if genre.Tag != "" {
			value.Genres = append(value.Genres, seerr.Genre{Name: genre.Tag})
		}
	}
	minutes := item.Duration / 60_000
	if mediaType == "tv" {
		value.Name, value.OriginalName, value.FirstAirDate = item.displayTitle(), item.OriginalTitle, item.OriginallyAvailableAt
		if minutes > 0 && minutes <= 1_440 {
			value.EpisodeRunTime = []uint16{uint16(minutes)}
		}
		if item.IsContinuingSeries != nil {
			value.Status = "Ended"
			if *item.IsContinuingSeries {
				value.Status = "Returning Series"
			}
		}
		for _, network := range item.Networks {
			if network.Tag != "" {
				value.Networks = append(value.Networks, seerr.Network{Name: network.Tag})
			}
		}
		seasons, err := source.children(ctx, item.RatingKey)
		if err != nil {
			return seerr.Metadata{}, err
		}
		for _, season := range seasons {
			if season.Type == "season" && season.Index >= 0 {
				value.Seasons = append(value.Seasons, seerr.SeasonSummary{SeasonNumber: season.Index})
			}
		}
		return value, nil
	}
	value.Title, value.OriginalTitle, value.ReleaseDate = item.displayTitle(), item.OriginalTitle, item.OriginallyAvailableAt
	if minutes > 0 && minutes <= 1_440 {
		runtime := uint16(minutes)
		value.Runtime = &runtime
	}
	return value, nil
}

// SeasonMetadata lists one season's episodes of a series by TMDB id.
func (source *PlexDiscovery) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error) {
	show, err := source.match(ctx, "tv", tmdbID)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	seasons, err := source.children(ctx, show.RatingKey)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	for _, candidate := range seasons {
		if candidate.Type != "season" || candidate.Index != int(season) {
			continue
		}
		episodes, err := source.children(ctx, candidate.RatingKey)
		if err != nil {
			return seerr.SeasonMetadata{}, err
		}
		result := seerr.SeasonMetadata{SeasonNumber: season, Episodes: []seerr.EpisodeMetadata{}}
		if id, parseErr := strconv.ParseInt(candidate.guid("tmdb"), 10, 64); parseErr == nil {
			result.ID = id
		}
		for _, episode := range episodes {
			if episode.Type != "episode" || episode.Index <= 0 || episode.Index > 32_767 {
				continue
			}
			number := seerr.EpisodeMetadata{EpisodeNumber: int16(episode.Index), Name: episode.Title, AirDate: episode.OriginallyAvailableAt}
			if id, parseErr := strconv.ParseInt(episode.guid("tmdb"), 10, 64); parseErr == nil {
				number.ID = id
			}
			result.Episodes = append(result.Episodes, number)
		}
		return result, nil
	}
	return seerr.SeasonMetadata{}, ErrIdentityUnavailable
}
