package metadataproviders

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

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
