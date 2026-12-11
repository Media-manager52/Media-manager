package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestTMDBResolverFindsMovieAndSeriesAndCaches(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing token")
		}
		switch r.URL.Path {
		case "/find/tt2531336":
			_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[{"name":"Lupin","first_air_date":"2021-01-08"}]}`))
		case "/find/tt0133093":
			_, _ = w.Write([]byte(`{"movie_results":[{"title":"The Matrix","release_date":"1999-03-30"}],"tv_results":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	series, err := resolver.Meta(context.Background(), "series", "tt2531336")
	if err != nil {
		t.Fatal(err)
	}
	if series.Name != "Lupin" || series.FirstYear() != 2021 {
		t.Fatalf("series = %#v", series)
	}
	movie, err := resolver.Meta(context.Background(), "movie", "tt0133093")
	if err != nil {
		t.Fatal(err)
	}
	if movie.Name != "The Matrix" || movie.FirstYear() != 1999 {
		t.Fatalf("movie = %#v", movie)
	}
	if _, err := resolver.Meta(context.Background(), "series", "tt2531336"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2 (cache should avoid a third)", calls.Load())
	}
}

func TestTMDBResolverSearchesNordicTitlesByOriginalName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt2960144":
			_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[{"name":"Seaside Hotel","original_name":"Badehotellet","original_language":"da","first_air_date":"2013-01-06"}]}`))
		case "/find/tt1520211":
			_, _ = w.Write([]byte(`{"movie_results":[],"tv_results":[{"name":"Squid Game","original_name":"오징어 게임","original_language":"ko","first_air_date":"2021-09-17"}]}`))
		case "/find/tt1764651":
			_, _ = w.Write([]byte(`{"movie_results":[{"title":"The Hunt","original_title":"Jagten","original_language":"da","release_date":"2012-08-30"}],"tv_results":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	for _, tc := range []struct{ kind, imdb, want string }{
		{"series", "tt2960144", "Badehotellet"},
		{"series", "tt1520211", "Squid Game"},
		{"movie", "tt1764651", "Jagten"},
	} {
		meta, err := resolver.Meta(context.Background(), tc.kind, tc.imdb)
		if err != nil {
			t.Fatal(err)
		}
		if meta.Name != tc.want {
			t.Fatalf("%s name = %q, want %q", tc.imdb, meta.Name, tc.want)
		}
	}
}

func TestTMDBResolverRejectsMissingToken(t *testing.T) {
	if resolver := newTMDBResolver("https://example.test", ""); resolver != nil {
		t.Fatal("resolver without token should be nil")
	}
}

func TestTMDBDanishMetaUsesSeparateCacheFromEnglishMeta(t *testing.T) {
	var findCalls, detailCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt2294629":
			findCalls.Add(1)
			_, _ = w.Write([]byte(`{"movie_results":[{"id":109445,"title":"Frozen","original_title":"Frozen","original_language":"en","release_date":"2013-11-20"}]}`))
		case "/movie/109445":
			detailCalls.Add(1)
			if r.URL.Query().Get("language") != "da-DK" {
				t.Errorf("language = %q, want da-DK", r.URL.Query().Get("language"))
			}
			_, _ = w.Write([]byte(`{"title":"Frost","original_title":"Frozen","original_language":"en","overview":"Dansk handling","genres":[{"name":"Animation"},{"name":"Familie"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	en, err := resolver.Meta(context.Background(), "movie", "tt2294629")
	if err != nil || en.Name != "Frozen" {
		t.Fatalf("first Meta = %#v, %v", en, err)
	}
	da, err := resolver.DanishMeta(context.Background(), "movie", "tt2294629")
	if err != nil || da.Name != "Frost" || da.Description != "Dansk handling" || len(da.Genres) != 2 {
		t.Fatalf("DanishMeta = %#v, %v", da, err)
	}
	// Repeat both calls: each hits its own cache without extra requests.
	en2, err := resolver.Meta(context.Background(), "movie", "tt2294629")
	if err != nil || en2.Name != "Frozen" {
		t.Fatalf("cached Meta = %#v, %v", en2, err)
	}
	da2, err := resolver.DanishMeta(context.Background(), "movie", "tt2294629")
	if err != nil || da2.Name != "Frost" {
		t.Fatalf("cached DanishMeta = %#v, %v", da2, err)
	}
	if findCalls.Load() != 2 || detailCalls.Load() != 1 {
		t.Fatalf("calls find=%d detail=%d, want 2 and 1", findCalls.Load(), detailCalls.Load())
	}
}

func newTMDBResolver(base, token string) *tmdbResolver {
	return (config{TMDBBaseURL: base, TMDBToken: token}).tmdbResolver()
}
