package stremio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// "Da Susan blev narkosmugler" (TV 2, 2026) is only on TMDB: Cinemeta search
// found nothing, so Nuvio could not find it at all.
func TestTMDBSearchRowsFindTMDBOnlyTitles(t *testing.T) {
	mm, root := fixture(t)
	server, a := newTestAddon(t, mm, root)
	var searches atomic.Int32
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/multi":
			searches.Add(1)
			if q := r.URL.Query().Get("query"); q != "susan narkosmugler" && q != "susan" || r.URL.Query().Get("language") != "da-DK" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"results":[{"id":1844141,"media_type":"movie","title":"Da Susan blev Narkosmugler","overview":"68-årige Susan anholdes","release_date":"2026-11-25","poster_path":"/p.jpg"},{"id":0,"media_type":"movie","title":"broken"},{"id":7,"media_type":"person","name":"Susan Someone"},{"id":99,"media_type":"tv","name":"Susan Serie","first_air_date":""}]}`)
		case "/movie/1844141":
			// The title page lacks every date the search result showed.
			_, _ = io.WriteString(w, `{"title":"Da Susan blev Narkosmugler","release_date":"","imdb_id":null,"release_dates":{"results":[]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tmdb.Close)
	a.tmdb = newTMDBResolver(tmdb.URL, "token")

	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	for _, id := range []string{tmdbSearchMovieID, tmdbSearchSeriesID} {
		if !strings.Contains(body, `"id":"`+id+`"`) {
			t.Fatalf("manifest lacks %s: %s", id, body)
		}
	}

	url := server.URL + "/" + testToken + "/catalog/movie/" + tmdbSearchMovieID + "/search=susan%20narkosmugler.json"
	_, body = get(t, url)
	var page struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Metas) != 1 || page.Metas[0]["id"] != "tmdb:1844141" || page.Metas[0]["releaseInfo"] != "2026" || page.Metas[0]["poster"] != "https://image.tmdb.org/t/p/w500/p.jpg" {
		t.Fatalf("metas = %#v", page.Metas)
	}
	_, _ = get(t, url) // cached
	_, body = get(t, server.URL+"/"+testToken+"/catalog/series/"+tmdbSearchSeriesID+"/search=susan.json")
	if !strings.Contains(body, `"id":"tmdb:99"`) || strings.Contains(body, "releaseInfo") {
		t.Fatalf("series body = %s", body)
	}
	if searches.Load() != 2 {
		t.Fatalf("TMDB searches = %d, want 2 (one per query)", searches.Load())
	}
	meta, err := a.tmdb.TMDBMeta(context.Background(), "movie", 1844141)
	if err != nil || meta.FirstYear() != 2026 {
		t.Fatalf("playback title = %#v, %v; want the search result's year", meta, err)
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/catalog/series/"+tmdbSearchMovieID+"/search=susan.json"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong type status = %d", response.StatusCode)
	}
}

func TestTMDBSearchHiddenForKids(t *testing.T) {
	a := &addon{cfg: config{KidsMode: true}, tmdb: newTMDBResolver("https://example.test", "token")}
	if rows := a.tmdbSearchManifestRows(); rows != nil {
		t.Fatalf("kids rows = %#v", rows)
	}
	a = &addon{}
	if rows := a.tmdbSearchManifestRows(); rows != nil {
		t.Fatalf("rows without TMDB = %#v", rows)
	}
}

// TMDB often leaves release_date empty on a premiere day while the Danish
// release date is set; without a year the stream search was skipped.
func TestTMDBTitleFallsBackToReleaseDates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1844141":
			if r.URL.RawQuery != "" && !strings.Contains(r.URL.RawQuery, "release_dates") { // bare query = English overview fallback
				t.Errorf("movie query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"title":"Da Susan blev Narkosmugler","release_date":"","imdb_id":null,"release_dates":{"results":[{"iso_3166_1":"DK","release_dates":[{"release_date":"2026-11-25T00:00:00.000Z"}]},{"iso_3166_1":"SE","release_dates":[{"release_date":"2027-01-02T00:00:00.000Z"}]}]}}`)
		case "/tv/5":
			_, _ = io.WriteString(w, `{"name":"Ny Serie","first_air_date":"","seasons":[{"season_number":0,"air_date":"2020-01-01"},{"season_number":1,"air_date":"2026-11-20"}]}`)
		case "/tv/6":
			_, _ = io.WriteString(w, `{"name":"Ingen Dato","first_air_date":"","seasons":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	r := newTMDBResolver(server.URL, "token")
	movie, err := r.TMDBMeta(context.Background(), "movie", 1844141)
	if err != nil || movie.FirstYear() != 2026 {
		t.Fatalf("movie = %#v, %v", movie, err)
	}
	series, err := r.TMDBMeta(context.Background(), "series", 5)
	if err != nil || series.FirstYear() != 2026 {
		t.Fatalf("series = %#v, %v (specials must not count)", series, err)
	}
	if _, err := r.TMDBMeta(context.Background(), "series", 6); err == nil {
		t.Fatal("a title without any date should still be refused")
	}
	full, err := r.FullMeta(context.Background(), "movie", "tmdb:1844141")
	if err != nil || full["releaseInfo"] != "2026" || full["released"] != "2026-11-25T00:00:00.000Z" {
		t.Fatalf("full meta = %#v, %v", full, err)
	}
}

// The title page should be Danish, and a brand-new title whose poster_path is
// still empty should use the artwork TMDB already lists.
func TestTMDBFullMetaIsDanishWithArtworkFallback(t *testing.T) {
	var englishCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/movie/1844141":
			if q.Get("language") != "da-DK" || !strings.Contains(q.Get("append_to_response"), "images") || q.Get("include_image_language") != "da,null,en" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"title":"Da Susan blev Narkosmugler","overview":"68-årige Susan anholdes","release_date":"2026-11-25","poster_path":null,"images":{"posters":[{"file_path":"/p.jpg"}],"backdrops":[]}}`)
		case "/movie/2":
			if q.Get("language") == "" {
				englishCalls.Add(1)
				_, _ = io.WriteString(w, `{"title":"Foreign","overview":"English text"}`)
				return
			}
			_, _ = io.WriteString(w, `{"title":"Udenlandsk","overview":"","release_date":"2020-01-01","poster_path":"/own.jpg","images":{"posters":[{"file_path":"/other.jpg"}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	r := newTMDBResolver(server.URL, "token")
	meta, err := r.FullMeta(context.Background(), "movie", "tmdb:1844141")
	if err != nil || meta["description"] != "68-årige Susan anholdes" || meta["poster"] != "https://image.tmdb.org/t/p/w780/p.jpg" {
		t.Fatalf("meta = %#v, %v", meta, err)
	}
	if _, ok := meta["background"]; ok {
		t.Fatalf("no backdrop exists: %#v", meta)
	}
	meta, err = r.FullMeta(context.Background(), "movie", "tmdb:2")
	if err != nil || meta["name"] != "Udenlandsk" || meta["description"] != "English text" || meta["poster"] != "https://image.tmdb.org/t/p/w780/own.jpg" || englishCalls.Load() != 1 {
		t.Fatalf("meta = %#v, %v, english calls %d", meta, err, englishCalls.Load())
	}
}

// When Media Manager reports a provider still loading (OldBoys behind its
// pacing), the stream list is cached only briefly so a reopen shows it.
func TestUsenetSearchMarksIncompleteLists(t *testing.T) {
	state := "deferred"
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":{"releases":[],"providers":[{"name":"NZBgeek {DK}","state":"complete"},{"name":"OldBoys {DK}","state":"`+state+`"}]}}`)
	}))
	defer mm.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.tmdb = newTMDBResolver("https://unused.example", "token")
	a.tmdb.searchDates = map[string]string{}
	a.tmdb.cache["title:movie:5"] = tmdbCacheEntry{meta: cinemetaMeta{Name: "Film", Year: "2026"}, until: time.Now().Add(time.Hour)}
	target, ok := parseStreamTarget("movie", "tmdb:5")
	if !ok {
		t.Fatal("target rejected")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if !a.usenet.wasIncomplete("movie:tmdb:5") {
		t.Fatal("deferred provider not noted")
	}
	state = "complete"
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if a.usenet.wasIncomplete("movie:tmdb:5") {
		t.Fatal("complete search still marked incomplete")
	}
}

func TestTMDBSearchCachesSharedAnswersAndSendsDanishParams(t *testing.T) {
	var calls atomic.Int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/multi" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		q := r.URL.Query()
		if q.Get("language") != "da-DK" || q.Get("include_adult") != "false" || q.Get("page") != "1" || q.Get("query") != "Susan" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"results":[{"id":10,"media_type":"movie","title":"Susan Film","overview":"Dansk film","release_date":"2026-01-02"},{"id":11,"media_type":"tv","name":"Susan Serie","overview":"Dansk serie","first_air_date":"2025-03-04"}]}`)
	}))
	defer fake.Close()
	resolver := newTMDBResolver(fake.URL, "test-token")
	ctx := context.Background()
	movies, err := resolver.Search(ctx, "movie", "Susan")
	if err != nil || len(movies) != 1 || movies[0]["description"] != "Dansk film" {
		t.Fatalf("movies = %#v, %v", movies, err)
	}
	moviesAgain, err := resolver.Search(ctx, "movie", "susan")
	if err != nil || len(moviesAgain) != 1 || moviesAgain[0]["id"] != "tmdb:10" {
		t.Fatalf("cached movies = %#v, %v", moviesAgain, err)
	}
	series, err := resolver.Search(ctx, "series", "susan")
	if err != nil || len(series) != 1 || series[0]["id"] != "tmdb:11" || series[0]["description"] != "Dansk serie" {
		t.Fatalf("series = %#v, %v", series, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("search calls = %d, want 1 shared multi-search", calls.Load())
	}
}

func TestTMDBSearchBacksOffOn429AndReturnsClearErrors(t *testing.T) {
	var calls atomic.Int32
	var healthy atomic.Bool
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !healthy.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, `{"results":[{"id":10,"media_type":"movie","title":"Susan Film"}]}`)
	}))
	defer fake.Close()
	resolver := newTMDBResolver(fake.URL, "test-token")
	resolver.gate.base = 20 * time.Millisecond
	ctx := context.Background()
	if _, err := resolver.Search(ctx, "movie", "susan"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("429 error = %v", err)
	}
	start := time.Now()
	if _, err := resolver.Search(ctx, "movie", "susan"); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("second 429 error = %v", err)
	}
	if time.Since(start) < resolver.gate.base {
		t.Fatalf("second search did not wait for backoff: %s", time.Since(start))
	}
	healthy.Store(true)
	metas, err := resolver.Search(ctx, "movie", "susan")
	if err != nil || len(metas) != 1 {
		t.Fatalf("recovered search = %#v, %v", metas, err)
	}
	if calls.Load() != 3 {
		t.Fatalf("search calls = %d, want 3", calls.Load())
	}

	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	broken := newTMDBResolver(closedURL, "test-token")
	if _, err := broken.Search(ctx, "movie", "susan"); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("network error = %v", err)
	}
	var nilResolver *tmdbResolver
	if _, err := nilResolver.Search(ctx, "movie", "susan"); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("nil error = %v", err)
	}
}
