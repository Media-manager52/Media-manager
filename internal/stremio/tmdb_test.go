package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestTMDBResolverCachesBackdropAndTitle(t *testing.T) {
	var backdropCalls, titleCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt0133093":
			backdropCalls.Add(1)
			_, _ = w.Write([]byte(`{"movie_results":[{"backdrop_path":"/matrix.jpg"}],"tv_results":[]}`))
		case "/movie/603":
			titleCalls.Add(1)
			_, _ = w.Write([]byte(`{"title":"The Matrix","release_date":"1999-03-30","external_ids":{"imdb_id":"tt0133093"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	resolver := newTMDBResolver(server.URL, "test-token")

	first, err := resolver.Backdrop(context.Background(), "movie", "tt0133093")
	if err != nil || first != tmdbImageBase+"/matrix.jpg" {
		t.Fatalf("backdrop = %q, %v", first, err)
	}
	second, err := resolver.Backdrop(context.Background(), "movie", "tt0133093")
	if err != nil || second != first {
		t.Fatalf("cached backdrop = %q, %v", second, err)
	}
	meta, err := resolver.TMDBMeta(context.Background(), "movie", 603)
	if err != nil || meta.Name != "The Matrix" || meta.FirstYear() != 1999 {
		t.Fatalf("title = %#v, %v", meta, err)
	}
	again, err := resolver.TMDBMeta(context.Background(), "movie", 603)
	if err != nil || again.Name != meta.Name {
		t.Fatalf("cached title = %#v, %v", again, err)
	}
	if backdropCalls.Load() != 1 || titleCalls.Load() != 1 {
		t.Fatalf("calls backdrop=%d title=%d, want 1 each", backdropCalls.Load(), titleCalls.Load())
	}
}

func TestTMDBResolverBacksOffAfter429(t *testing.T) {
	var calls atomic.Int32
	var healthy atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !healthy.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"movie_results":[{"title":"The Matrix","release_date":"1999-03-30"}]}`))
	}))
	defer server.Close()
	resolver := newTMDBResolver(server.URL, "test-token")
	resolver.gate.base = 20 * time.Millisecond

	start := time.Now()
	if _, err := resolver.Meta(context.Background(), "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("first error = %v, want HTTP 429", err)
	}
	if time.Since(start) >= resolver.gate.base {
		t.Fatal("first 429 should not wait before answering")
	}
	if _, err := resolver.Meta(context.Background(), "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("second error = %v, want HTTP 429", err)
	}
	secondWait := time.Since(start)
	if secondWait < resolver.gate.base {
		t.Fatalf("second request after %s, want at least %s backoff", secondWait, resolver.gate.base)
	}
	healthy.Store(true)
	meta, err := resolver.Meta(context.Background(), "movie", "tt0133093")
	if err != nil || meta.Name != "The Matrix" {
		t.Fatalf("recovered meta = %#v, %v", meta, err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3 (one per call, no silent retries)", calls.Load())
	}
	// A successful answer clears the penalty.
	resolver.mu.Lock()
	resolver.cache = map[string]tmdbCacheEntry{}
	resolver.mu.Unlock()
	if _, err := resolver.Meta(context.Background(), "movie", "tt0133093"); err != nil {
		t.Fatal(err)
	}
}

func TestTMDBResolverNetworkErrorsAreClearAndSafe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	serverURL := server.URL
	server.Close()
	resolver := newTMDBResolver(serverURL, "test-token")
	ctx := context.Background()
	if _, err := resolver.Meta(ctx, "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "TMDB is unreachable") {
		t.Fatalf("Meta error = %v", err)
	}
	if _, err := resolver.Backdrop(ctx, "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "TMDB is unreachable") {
		t.Fatalf("Backdrop error = %v", err)
	}
	if _, err := resolver.TMDBMeta(ctx, "movie", 603); err == nil || !strings.Contains(err.Error(), "TMDB is unreachable") {
		t.Fatalf("TMDBMeta error = %v", err)
	}
	if _, err := resolver.Search(ctx, "movie", "matrix"); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("Search error = %v", err)
	}

	var nilResolver *tmdbResolver
	if _, err := nilResolver.Meta(ctx, "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil Meta error = %v", err)
	}
	if _, err := nilResolver.Backdrop(ctx, "movie", "tt0133093"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil Backdrop error = %v", err)
	}
	if _, err := nilResolver.TMDBMeta(ctx, "movie", 603); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil TMDBMeta error = %v", err)
	}
	if _, err := nilResolver.Search(ctx, "movie", "matrix"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil Search error = %v", err)
	}
	if _, err := nilResolver.streamID(ctx, "movie", "tmdb:603"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil streamID error = %v", err)
	}
	if id, err := nilResolver.streamID(ctx, "movie", "tt0133093"); err != nil || id != "tt0133093" {
		t.Fatalf("nil passthrough streamID = %q, %v", id, err)
	}
}

func TestTMDBResolverSendsDanishLanguageParameters(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/find/tt2294629":
			_, _ = w.Write([]byte(`{"movie_results":[{"id":109445,"original_title":"Frozen","original_language":"en"}]}`))
		case "/movie/109445":
			if q.Get("language") != "da-DK" {
				t.Errorf("language = %q, want da-DK", q.Get("language"))
			}
			if q.Get("include_image_language") == "" {
				t.Error("missing include_image_language")
			}
			_, _ = w.Write([]byte(`{"id":109445,"title":"Frost","overview":"Dansk handling","release_date":"2013-11-20","external_ids":{"imdb_id":"tt2294629"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	resolver := newTMDBResolver(fake.URL, "test-token")
	if _, err := resolver.DanishMeta(context.Background(), "movie", "tt2294629"); err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.FullMeta(context.Background(), "movie", "tt2294629"); err != nil {
		t.Fatal(err)
	}
}

func TestTMDBTitleUsesNordicOriginalNameWithoutIMDbLink(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1863063":
			_, _ = w.Write([]byte(`{"title":"Chat - A Film About Rasmus Søndergaard","original_title":"Chat - En film om Rasmus Søndergaard","original_language":"da","release_date":"2026-12-18","imdb_id":null}`))
		case "/tv/327000":
			_, _ = w.Write([]byte(`{"name":"The Secret","original_name":"Hemmeligheden","original_language":"da","first_air_date":"2026-11-01"}`))
		case "/movie/999":
			_, _ = w.Write([]byte(`{"title":"Parasite","original_title":"기생충","original_language":"ko","release_date":"2019-05-30"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	resolver := newTMDBResolver(fake.URL, "test-token")
	movie, err := resolver.TMDBMeta(context.Background(), "movie", 1863063)
	if err != nil || movie.Name != "Chat - En film om Rasmus Søndergaard" || movie.FirstYear() != 2026 {
		t.Fatalf("movie = %#v, %v", movie, err)
	}
	series, err := resolver.TMDBMeta(context.Background(), "series", 327000)
	if err != nil || series.Name != "Hemmeligheden" || series.FirstYear() != 2026 {
		t.Fatalf("series = %#v, %v", series, err)
	}
	korean, err := resolver.TMDBMeta(context.Background(), "movie", 999)
	if err != nil || korean.Name != "Parasite" {
		t.Fatalf("korean = %#v, %v (non-Nordic should keep English title)", korean, err)
	}
}
