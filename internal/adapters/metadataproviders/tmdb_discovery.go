package metadataproviders

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
)

// The methods below let TMDB answer title search and discovery directly when
// no Seerr is connected. They return the same shapes as Seerr's TMDB proxy
// (Seerr's routes are a thin layer over these TMDB routes), so search, the
// title page and adding a title behave the same with or without Seerr. The
// language is en-US, as Seerr's default locale, so a title keeps the same
// catalogue name whichever source found it.

const discoveryLanguage = "en-US"

var (
	discoveryIMDbQuery    = regexp.MustCompile(`(?i)^(?:https?://)?(?:(?:www|m)\.)?imdb\.com/title/(tt\d{5,10})(?:[/?#].*)?$|^(tt\d{5,10})$`)
	discoveryTrailingYear = regexp.MustCompile(`^\s*(.+?)\s+\(?((?:18[89]\d|19\d\d|20\d\d))\)?\s*$`)
)

func extractDiscoveryIMDb(query string) string {
	match := discoveryIMDbQuery.FindStringSubmatch(strings.TrimSpace(query))
	if match == nil {
		return ""
	}
	if match[1] != "" {
		return strings.ToLower(match[1])
	}
	return strings.ToLower(match[2])
}

func splitDiscoveryYear(query string) (title, year string, ok bool) {
	match := discoveryTrailingYear.FindStringSubmatch(query)
	if match == nil {
		return "", "", false
	}
	title = strings.TrimSpace(match[1])
	if title == "" {
		return "", "", false
	}
	return title, match[2], true
}

type tmdbSearchResultItem struct {
	ID           int64  `json:"id"`
	MediaType    string `json:"media_type"`
	Title        string `json:"title"`
	Name         string `json:"name"`
	ReleaseDate  string `json:"release_date"`
	FirstAirDate string `json:"first_air_date"`
	Overview     string `json:"overview"`
	PosterPath   string `json:"poster_path"`
}

type tmdbSearchPage struct {
	Page         int                    `json:"page"`
	TotalPages   int                    `json:"total_pages"`
	TotalResults int                    `json:"total_results"`
	Results      []tmdbSearchResultItem `json:"results"`
}

type tmdbSeason struct {
	ID           int64 `json:"id"`
	SeasonNumber int16 `json:"season_number"`
	Episodes     []struct {
		ID            int64  `json:"id"`
		EpisodeNumber int16  `json:"episode_number"`
		Name          string `json:"name"`
		AirDate       string `json:"air_date"`
	} `json:"episodes"`
}

type tmdbDiscoveryPayload struct {
	tmdbPayload
	IMDbID  string `json:"imdb_id"`
	Seasons []struct {
		SeasonNumber int `json:"season_number"`
	} `json:"seasons"`
	// Networks shadows the embedded field to also read each network's ID.
	Networks []struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		OriginCountry string `json:"origin_country"`
	} `json:"networks"`
}

func (client *TMDBClient) get(ctx context.Context, path string, values map[string]string, target any) error {
	endpoint := client.client.endpoint(path)
	query := endpoint.Query()
	for key, value := range values {
		query.Set(key, value)
	}
	// TMDB, like Seerr, wants %20 rather than '+' for spaces in a query.
	endpoint.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return ErrProviderUnavailable
	}
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("Accept", "application/json")
	response, err := client.client.http.Do(request)
	if err != nil {
		return ErrProviderUnavailable
	}
	return client.client.decode(response, target)
}

// Check confirms that the read access token is accepted.
func (client *TMDBClient) Check(ctx context.Context) error {
	var payload struct {
		Success bool `json:"success"`
	}
	if err := client.get(ctx, "/3/authentication", nil, &payload); err != nil {
		return err
	}
	if !payload.Success {
		return ErrProviderUnavailable
	}
	return nil
}

// Search finds movies and series by title, like Seerr's /api/v1/search.
// Bare IMDb IDs/URLs use /3/find, and queries with a trailing 4-digit year
// ("Chat 2026") filter via /3/search/movie and /3/search/tv before falling
// back to /3/search/multi so titles like "Blade Runner 2049" still match.
func (client *TMDBClient) Search(ctx context.Context, query string, page int) (seerr.SearchPage, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 || len(query) > 200 || page < 1 || page > 100 {
		return seerr.SearchPage{}, ErrInvalidConfig
	}
	if imdb := extractDiscoveryIMDb(query); imdb != "" {
		return client.searchByIMDb(ctx, imdb, page)
	}
	if title, year, ok := splitDiscoveryYear(query); ok {
		byYear, err := client.searchByYear(ctx, title, year, page)
		if err != nil {
			return seerr.SearchPage{}, err
		}
		if len(byYear.Results) > 0 || page > 1 {
			return byYear, nil
		}
	}
	return client.searchMulti(ctx, query, page)
}

func (client *TMDBClient) searchMulti(ctx context.Context, query string, page int) (seerr.SearchPage, error) {
	var payload tmdbSearchPage
	if err := client.get(ctx, "/3/search/multi", map[string]string{"query": query, "page": strconv.Itoa(page), "language": discoveryLanguage, "include_adult": "false"}, &payload); err != nil {
		return seerr.SearchPage{}, err
	}
	return toSeerrSearchPage(payload), nil
}

func (client *TMDBClient) searchByIMDb(ctx context.Context, imdb string, page int) (seerr.SearchPage, error) {
	if page > 1 {
		return seerr.SearchPage{Page: page, TotalPages: 1, TotalResults: 0, Results: []seerr.SearchResult{}}, nil
	}
	var payload struct {
		Movies []tmdbSearchResultItem `json:"movie_results"`
		Shows  []tmdbSearchResultItem `json:"tv_results"`
	}
	if err := client.get(ctx, "/3/find/"+url.PathEscape(imdb), map[string]string{"external_source": "imdb_id", "language": discoveryLanguage}, &payload); err != nil {
		return seerr.SearchPage{}, err
	}
	results := make([]seerr.SearchResult, 0, len(payload.Movies)+len(payload.Shows))
	for _, item := range payload.Movies {
		results = append(results, toSeerrSearchResult(item, "movie"))
	}
	for _, item := range payload.Shows {
		results = append(results, toSeerrSearchResult(item, "tv"))
	}
	return seerr.SearchPage{Page: 1, TotalPages: 1, TotalResults: len(results), Results: results}, nil
}

func (client *TMDBClient) searchByYear(ctx context.Context, title, year string, page int) (seerr.SearchPage, error) {
	var movies, shows tmdbSearchPage
	movieErr := client.get(ctx, "/3/search/movie", map[string]string{"query": title, "year": year, "page": strconv.Itoa(page), "language": discoveryLanguage, "include_adult": "false"}, &movies)
	tvErr := client.get(ctx, "/3/search/tv", map[string]string{"query": title, "first_air_date_year": year, "page": strconv.Itoa(page), "language": discoveryLanguage, "include_adult": "false"}, &shows)
	if movieErr != nil && tvErr != nil {
		return seerr.SearchPage{}, movieErr
	}
	results := make([]seerr.SearchResult, 0, len(movies.Results)+len(shows.Results))
	if movieErr == nil {
		for _, item := range movies.Results {
			results = append(results, toSeerrSearchResult(item, "movie"))
		}
	}
	if tvErr == nil {
		for _, item := range shows.Results {
			results = append(results, toSeerrSearchResult(item, "tv"))
		}
	}
	totalPages := max(movies.TotalPages, shows.TotalPages)
	if totalPages == 0 && len(results) > 0 {
		totalPages = 1
	}
	return seerr.SearchPage{
		Page:         page,
		TotalPages:   totalPages,
		TotalResults: movies.TotalResults + shows.TotalResults,
		Results:      results,
	}, nil
}

func toSeerrSearchPage(payload tmdbSearchPage) seerr.SearchPage {
	result := seerr.SearchPage{Page: payload.Page, TotalPages: payload.TotalPages, TotalResults: payload.TotalResults, Results: make([]seerr.SearchResult, 0, len(payload.Results))}
	for _, item := range payload.Results {
		result.Results = append(result.Results, toSeerrSearchResult(item, ""))
	}
	return result
}

func toSeerrSearchResult(item tmdbSearchResultItem, forcedType string) seerr.SearchResult {
	mediaType := item.MediaType
	if forcedType != "" {
		mediaType = forcedType
	}
	return seerr.SearchResult{ID: item.ID, MediaType: mediaType, Title: item.Title, Name: item.Name, ReleaseDate: item.ReleaseDate, FirstAirDate: item.FirstAirDate, Overview: item.Overview, PosterPath: item.PosterPath}
}

// Metadata returns one movie or series, like Seerr's /api/v1/movie/{id} and
// /api/v1/tv/{id}.
func (client *TMDBClient) Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error) {
	if tmdbID <= 0 || mediaType != "movie" && mediaType != "tv" {
		return seerr.Metadata{}, ErrInvalidConfig
	}
	var payload tmdbDiscoveryPayload
	if err := client.get(ctx, "/3/"+mediaType+"/"+strconv.FormatInt(tmdbID, 10), map[string]string{"language": discoveryLanguage, "append_to_response": "external_ids"}, &payload); err != nil {
		return seerr.Metadata{}, err
	}
	if payload.ID != tmdbID {
		return seerr.Metadata{}, ErrIdentityConflict
	}
	value := seerr.Metadata{
		ID: payload.ID, Title: payload.Title, Name: payload.Name, OriginalTitle: payload.OriginalTitle, OriginalName: payload.OriginalName,
		Overview: payload.Overview, OriginalLanguage: payload.OriginalLanguage, ReleaseDate: payload.ReleaseDate, FirstAirDate: payload.FirstAirDate,
		Status: payload.Status, PosterPath: payload.PosterPath, BackdropPath: payload.BackdropPath, VoteAverage: payload.VoteAverage, VoteCount: payload.VoteCount,
		OriginCountry: append([]string(nil), payload.OriginCountry...),
	}
	if payload.Runtime > 0 && payload.Runtime <= 1_440 {
		runtime := uint16(payload.Runtime)
		value.Runtime = &runtime
	}
	for _, minutes := range payload.EpisodeRunTime {
		if minutes > 0 && minutes <= 1_440 {
			value.EpisodeRunTime = append(value.EpisodeRunTime, uint16(minutes))
		}
	}
	for _, genre := range payload.Genres {
		value.Genres = append(value.Genres, seerr.Genre{ID: genre.ID, Name: genre.Name})
	}
	for _, country := range payload.ProductionCountries {
		value.ProductionCountries = append(value.ProductionCountries, seerr.Country{Code: country.Code, Name: country.Name})
	}
	for _, network := range payload.Networks {
		value.Networks = append(value.Networks, seerr.Network{ID: network.ID, Name: network.Name, OriginCountry: network.OriginCountry})
	}
	value.ExternalIDs.IMDbID = strings.TrimSpace(payload.ExternalIDs.IMDbID)
	if value.ExternalIDs.IMDbID == "" {
		value.ExternalIDs.IMDbID = strings.TrimSpace(payload.IMDbID)
	}
	if tvdb, err := strconv.ParseInt(string(payload.ExternalIDs.TVDBID), 10, 64); err == nil && tvdb > 0 {
		value.ExternalIDs.TVDBID = &tvdb
	}
	for _, season := range payload.Seasons {
		value.Seasons = append(value.Seasons, seerr.SeasonSummary{SeasonNumber: season.SeasonNumber})
	}
	return value, nil
}

// SeasonMetadata returns one season's episodes, like Seerr's
// /api/v1/tv/{id}/season/{n}.
func (client *TMDBClient) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error) {
	if tmdbID <= 0 || season < 0 {
		return seerr.SeasonMetadata{}, ErrInvalidConfig
	}
	var payload tmdbSeason
	if err := client.get(ctx, "/3/tv/"+strconv.FormatInt(tmdbID, 10)+"/season/"+strconv.Itoa(int(season)), map[string]string{"language": discoveryLanguage}, &payload); err != nil {
		return seerr.SeasonMetadata{}, err
	}
	if payload.SeasonNumber != season {
		return seerr.SeasonMetadata{}, ErrIdentityConflict
	}
	result := seerr.SeasonMetadata{ID: payload.ID, SeasonNumber: payload.SeasonNumber, Episodes: make([]seerr.EpisodeMetadata, 0, len(payload.Episodes))}
	for _, episode := range payload.Episodes {
		result.Episodes = append(result.Episodes, seerr.EpisodeMetadata{ID: episode.ID, EpisodeNumber: episode.EpisodeNumber, Name: episode.Name, AirDate: episode.AirDate})
	}
	return result, nil
}
