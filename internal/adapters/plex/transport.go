package plex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (client *Client) get(ctx context.Context, path string, query url.Values) ([]byte, error) {
	if !strings.HasPrefix(path, "/library/") || strings.Contains(path, "..") || strings.Contains(path, "//") {
		return nil, ErrInvalidConfig
	}
	return client.request(ctx, http.MethodGet, path, "", query)
}

func (client *Client) getPage(ctx context.Context, path string, query url.Values, start, size int) ([]byte, error) {
	if !strings.HasPrefix(path, "/library/") || strings.Contains(path, "..") || strings.Contains(path, "//") {
		return nil, ErrInvalidConfig
	}
	return client.requestWithHeaders(ctx, http.MethodGet, path, "", query, map[string]string{
		"X-Plex-Container-Start": strconv.Itoa(start),
		"X-Plex-Container-Size":  strconv.Itoa(size),
	})
}

func (client *Client) request(ctx context.Context, method, path, rawPath string, query url.Values) ([]byte, error) {
	return client.requestWithHeaders(ctx, method, path, rawPath, query, nil)
}

func (client *Client) requestWithHeaders(ctx context.Context, method, path, rawPath string, query url.Values, headers map[string]string) ([]byte, error) {
	endpoint := *client.base
	endpoint.Path = path
	endpoint.RawPath = rawPath
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, method, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-Plex-Token", client.token)
	request.Header.Set("Accept", "application/xml")
	request.Header.Set("X-Plex-Product", "Media Manager")
	request.Header.Set("X-Plex-Client-Identifier", "media-manager")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("Plex returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, client.responseLimit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > client.responseLimit {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}
