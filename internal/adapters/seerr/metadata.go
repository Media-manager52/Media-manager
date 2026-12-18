package seerr

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func (client *Client) Search(ctx context.Context, query string, page int) (SearchPage, error) {
	query = strings.TrimSpace(query)
	if len(query) < 2 || len(query) > 200 || page < 1 || page > 100 {
		return SearchPage{}, ErrInvalidConfig
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/search"
	values := endpoint.Query()
	values.Set("query", query)
	values.Set("page", strconv.Itoa(page))
	// Seerr's search route rejects application/x-www-form-urlencoded spaces
	// encoded as '+'. Preserve standard escaping while using RFC 3986 spaces.
	endpoint.RawQuery = strings.ReplaceAll(values.Encode(), "+", "%20")
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return SearchPage{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return SearchPage{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return SearchPage{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return SearchPage{}, err
	}
	if int64(len(body)) > client.responseLimit {
		return SearchPage{}, ErrResponseTooLarge
	}
	var result SearchPage
	if err := json.Unmarshal(body, &result); err != nil {
		return SearchPage{}, err
	}
	return result, nil
}

func (client *Client) Metadata(ctx context.Context, mediaType string, tmdbID int64) (Metadata, error) {
	if tmdbID <= 0 || (mediaType != "movie" && mediaType != "tv") {
		return Metadata{}, ErrInvalidConfig
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/" + mediaType + "/" + strconv.FormatInt(tmdbID, 10)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return Metadata{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return Metadata{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Metadata{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return Metadata{}, err
	}
	if int64(len(body)) > client.responseLimit {
		return Metadata{}, ErrResponseTooLarge
	}
	var result Metadata
	if err := json.Unmarshal(body, &result); err != nil {
		return Metadata{}, err
	}
	return result, nil
}

func (client *Client) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (SeasonMetadata, error) {
	if tmdbID <= 0 || season < 0 {
		return SeasonMetadata{}, ErrInvalidConfig
	}
	endpoint := *client.base
	endpoint.Path = strings.TrimSuffix(client.base.Path, "/") + "/api/v1/tv/" + strconv.FormatInt(tmdbID, 10) + "/season/" + strconv.Itoa(int(season))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return SeasonMetadata{}, err
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return SeasonMetadata{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return SeasonMetadata{}, fmt.Errorf("Seerr returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return SeasonMetadata{}, err
	}
	if int64(len(body)) > client.responseLimit {
		return SeasonMetadata{}, ErrResponseTooLarge
	}
	var result SeasonMetadata
	if err := json.Unmarshal(body, &result); err != nil {
		return SeasonMetadata{}, err
	}
	return result, nil
}

func (request Request) Identities() []Identity {
	var identities []Identity
	if request.Media.TMDBID != nil && *request.Media.TMDBID > 0 {
		identities = append(identities, Identity{Namespace: "tmdb", Value: strconv.FormatInt(*request.Media.TMDBID, 10)})
	}
	if request.Media.TVDBID != nil && *request.Media.TVDBID > 0 {
		identities = append(identities, Identity{Namespace: "tvdb", Value: strconv.FormatInt(*request.Media.TVDBID, 10)})
	}
	if strings.TrimSpace(request.Media.IMDbID) != "" {
		identities = append(identities, Identity{Namespace: "imdb", Value: request.Media.IMDbID})
	}
	return identities
}
