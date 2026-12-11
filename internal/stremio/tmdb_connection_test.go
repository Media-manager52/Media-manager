package stremio

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type tmdbTestTransport func(*http.Request) (*http.Response, error)

func (f tmdbTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestStreamLookupUsesCurrentWebsiteTMDBConnection(t *testing.T) {
	t.Setenv("STREMIO_ADDON_TOKEN", testToken)
	t.Setenv("STREMIO_PUBLIC_BASE_URL", "https://addon.example")
	for _, key := range []string{"TMDB_ACCESS_TOKEN", "TMDB_ACCESS_TOKEN_FILE", "STREMIO_TMDB_ACCESS_TOKEN", "STREMIO_TMDB_ACCESS_TOKEN_FILE", "STREMIO_TMDB_BASE_URL"} {
		t.Setenv(key, "")
	}
	var saved string
	cfg, err := loadConfig(Options{Token: "owner", Secrets: Secrets{TMDBToken: func(context.Context) (string, error) { return saved, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	a := newAddon(cfg, nil, cinemeta{})
	calls := 0
	a.tmdb.client.Transport = tmdbTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if saved == "" || req.Header.Get("Authorization") != "Bearer "+saved || req.URL.Host != "api.themoviedb.org" {
			t.Fatal("unexpected TMDB request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"title":"Test Concert","release_date":"2022-01-01","external_ids":{"imdb_id":null}}`)), Header: make(http.Header)}, nil
	})
	if _, err := a.tmdb.streamID(context.Background(), "movie", "tmdb:123"); err == nil || calls != 0 {
		t.Fatal("missing connection should fail before sending a request")
	}
	for id, key := range map[string]string{"tmdb:123": "first", "tmdb:124": "second"} {
		saved = key
		got, err := a.tmdb.streamID(context.Background(), "movie", id)
		if got != id || err != nil {
			t.Fatalf("streamID=%q err=%v", got, err)
		}
	}
	if calls != 2 {
		t.Fatalf("TMDB received %d calls", calls)
	}
	cfg.TMDBBaseURL = "https://custom.example"
	if cfg.tmdbResolver() != nil {
		t.Fatal("website credential available to a custom endpoint")
	}
	cfg.TMDBToken = "explicit"
	if r := cfg.tmdbResolver(); r == nil || r.token != "explicit" {
		t.Fatal("explicit addon configuration lost")
	}
}
