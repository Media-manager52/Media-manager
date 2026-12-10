package mdblist

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultAPIURL is MDBList's API, used with an account's API key.
const DefaultAPIURL = "https://api.mdblist.com"

// ErrKeyRefused means MDBList did not accept the API key.
var ErrKeyRefused = errors.New("MDBList did not accept the API key")

// CheckAPIKey asks MDBList who the key belongs to (GET /user). It returns nil
// when the key works, ErrKeyRefused when MDBList refuses it and ErrUnavailable
// otherwise. apiURL and transport are for tests; production passes "" and nil.
func CheckAPIKey(ctx context.Context, key, apiURL string, transport http.RoundTripper) error {
	key = strings.TrimSpace(key)
	if key == "" || len(key) > 200 || strings.ContainsAny(key, " \t\r\n/?#&") {
		return ErrKeyRefused
	}
	if apiURL == "" {
		apiURL = DefaultAPIURL
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	client := &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(apiURL, "/")+"/user?apikey="+url.QueryEscape(key), nil)
	if err != nil {
		return ErrUnavailable
	}
	request.Header.Set("Accept", "application/json")
	// MDBList refuses requests without a User-Agent.
	request.Header.Set("User-Agent", "Media Manager")
	response, err := client.Do(request)
	if err != nil {
		return ErrUnavailable
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden:
		return ErrKeyRefused
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return ErrUnavailable
	}
	var body map[string]any
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&body) != nil {
		return ErrUnavailable
	}
	// An invalid key can also come back as 200 with an error field; a
	// working one names its account.
	if message, _ := body["error"].(string); message != "" {
		return ErrKeyRefused
	}
	for _, field := range []string{"user_id", "username", "limits"} {
		if value, ok := body[field]; ok && value != nil && value != "" {
			return nil
		}
	}
	return ErrUnavailable
}
