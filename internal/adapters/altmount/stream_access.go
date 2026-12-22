package altmount

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

// ErrNoStreamKey means AltMount answered without an API key, so its stream
// endpoint cannot be used.
var ErrNoStreamKey = errors.New("AltMount reported no API key")

// StreamAccess turns on AltMount's stream endpoint when it is off and returns
// the API key that endpoint accepts. It reads the key with the login Media
// Manager already has for this AltMount, so the owner has nothing to copy. The
// AltMount installed together with Media Manager creates its admin (with a
// key) the first time its settings are read.
func (client *HTTPClient) StreamAccess(ctx context.Context) (string, error) {
	var config struct {
		APIKey  string `json:"api_key"`
		Stremio struct {
			Enabled *bool `json:"enabled"`
		} `json:"stremio"`
	}
	if err := client.providerJSON(ctx, http.MethodGet, "/api/config", nil, &config); err != nil {
		return "", err
	}
	if config.Stremio.Enabled == nil || !*config.Stremio.Enabled {
		patch := map[string]any{"stremio": map[string]any{"enabled": true}}
		if err := client.providerJSON(ctx, http.MethodPatch, "/api/config/stremio", patch, nil); err != nil {
			return "", err
		}
	}
	key := strings.TrimSpace(config.APIKey)
	if key == "" || hasControl(key) {
		return "", ErrNoStreamKey
	}
	return key, nil
}
