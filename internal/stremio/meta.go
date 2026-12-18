package stremio

import (
	"bytes"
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

// Series meta: Cinemeta's episode list (IMDb data) plus the episodes TheTVDB
// already knows but IMDb does not yet. Small Danish shows are often added to
// IMDb late or never (Jul på Hindsgavl had S01E01 only while TVDB listed two
// seasons), and Nuvio/Stremio can only open episodes the meta lists.
//
// Both profiles provide movie and series metadata without requiring another
// addon. Cinemeta is preferred for IMDb episode numbering; TMDB is the fallback
// and handles TMDB-native IDs. TVDB optionally extends aligned Cinemeta lists.

var imdbIDPattern = regexp.MustCompile(`^tt\d{5,10}$`)

const (
	metaCacheTTL      = 6 * time.Hour
	metaErrorCacheTTL = 10 * time.Minute
	metaClientMaxAge  = 3600
	metaFetchTimeout  = 10 * time.Second
	tvdbMaxPages      = 10
	tvdbCacheCapacity = 256
)

type tvdbEpisode struct {
	Season   int
	Number   int
	Name     string
	Aired    string // YYYY-MM-DD
	Overview string
	Image    string
	Runtime  int
}

type tvdbEpisodesEntry struct {
	episodes []tvdbEpisode
	err      error
	until    time.Time
}

type tvdbClient struct {
	base   string
	key    string
	client *http.Client

	mu         sync.Mutex
	token      string
	tokenUntil time.Time
	cache      map[string]tvdbEpisodesEntry
}

func newTVDBClient(base, key string, client *http.Client) *tvdbClient {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	key = strings.TrimSpace(key)
	if base == "" || key == "" {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: metaFetchTimeout}
	}
	return &tvdbClient{base: base, key: key, client: client, cache: map[string]tvdbEpisodesEntry{}}
}

var errTVDBUnauthorized = errors.New("TVDB rejected the token")

func (c *tvdbClient) login(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.token != "" && time.Now().Before(c.tokenUntil) {
		token := c.token
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()
	body, _ := json.Marshal(map[string]string{"apikey": c.key})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/login", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		if isTimeout(ctx, err) {
			warnTimeout("TVDB")
		}
		return "", fmt.Errorf("TVDB login: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("TVDB login returned HTTP %d", response.StatusCode)
	}
	var envelope struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&envelope); err != nil || envelope.Data.Token == "" {
		return "", fmt.Errorf("TVDB login returned no token")
	}
	c.mu.Lock()
	// TVDB tokens last a month; renew daily so a long-running container never
	// holds an expired one.
	c.token, c.tokenUntil = envelope.Data.Token, time.Now().Add(24*time.Hour)
	c.mu.Unlock()
	return envelope.Data.Token, nil
}

func (c *tvdbClient) get(ctx context.Context, path string, into any) error {
	ctx, cancel := withBudget(ctx, metaFetchTimeout)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.login(ctx)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := c.client.Do(request)
		if err != nil {
			if isTimeout(ctx, err) {
				warnTimeout("TVDB")
			}
			return fmt.Errorf("TVDB: %w", err)
		}
		if response.StatusCode == http.StatusUnauthorized && attempt == 0 {
			response.Body.Close()
			c.mu.Lock()
			c.token = ""
			c.mu.Unlock()
			continue
		}
		defer response.Body.Close()
		if response.StatusCode == http.StatusNotFound {
			return errNotOnTVDB
		}
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("TVDB %s returned HTTP %d", strings.SplitN(path, "?", 2)[0], response.StatusCode)
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 16<<20)).Decode(into); err != nil {
			return fmt.Errorf("TVDB returned invalid JSON: %w", err)
		}
		return nil
	}
	return errTVDBUnauthorized
}
