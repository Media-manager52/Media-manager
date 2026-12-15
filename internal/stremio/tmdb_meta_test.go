package stremio

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDanishMetaChoosesDanishTitleAndKeepsNordicOriginals(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt1000001":
			_, _ = io.WriteString(w, `{"movie_results":[{"id":101,"original_title":"Frozen","original_language":"en"}]}`)
		case "/movie/101":
			if r.URL.Query().Get("language") != "da-DK" {
				t.Errorf("detail language = %q, want da-DK", r.URL.Query().Get("language"))
			}
			_, _ = io.WriteString(w, `{"title":"Frost","original_title":"Frozen","original_language":"en","overview":"Dansk handling"}`)
		case "/find/tt1000002":
			_, _ = io.WriteString(w, `{"movie_results":[{"id":102,"original_title":"Jagten","original_language":"da"}]}`)
		case "/movie/102":
			_, _ = io.WriteString(w, `{"title":"The Hunt","original_title":"Jagten","original_language":"da"}`)
		case "/find/tt1000003":
			_, _ = io.WriteString(w, `{"tv_results":[{"id":103,"original_name":"Bron","original_language":"sv"}]}`)
		case "/tv/103":
			_, _ = io.WriteString(w, `{"name":"The Bridge","original_name":"Bron","original_language":"sv"}`)
		case "/find/tt1000004":
			_, _ = io.WriteString(w, `{"movie_results":[{"id":104,"original_title":"Flukt","original_language":"no"}]}`)
		case "/movie/104":
			_, _ = io.WriteString(w, `{"title":"Escape","original_title":"Flukt","original_language":"no"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	for _, tc := range []struct {
		kind, imdb, want string
	}{
		{"movie", "tt1000001", "Frost"},
		{"movie", "tt1000002", "Jagten"},
		{"series", "tt1000003", "Bron"},
		{"movie", "tt1000004", "Flukt"},
	} {
		got, err := resolver.DanishMeta(context.Background(), tc.kind, tc.imdb)
		if err != nil {
			t.Fatalf("%s: %v", tc.imdb, err)
		}
		if got.Name != tc.want {
			t.Fatalf("%s name = %q, want %q", tc.imdb, got.Name, tc.want)
		}
	}
}

func TestFullMetaSeriesFallsBackToEnglishOverview(t *testing.T) {
	var danishCalls, englishCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/42" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("language") {
		case "da-DK":
			danishCalls++
			_, _ = io.WriteString(w, `{"name":"Dansk serie","first_air_date":"2024-01-01","overview":"","seasons":[]}`)
		case "":
			englishCalls++
			_, _ = io.WriteString(w, `{"name":"English series","overview":"English overview."}`)
		default:
			t.Errorf("unexpected language %q", r.URL.Query().Get("language"))
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	meta, err := resolver.FullMeta(context.Background(), "series", "tmdb:42")
	if err != nil {
		t.Fatal(err)
	}
	if meta["name"] != "Dansk serie" || meta["description"] != "English overview." {
		t.Fatalf("meta = %#v", meta)
	}
	if danishCalls != 1 || englishCalls != 1 {
		t.Fatalf("calls danish=%d english=%d, want 1 and 1", danishCalls, englishCalls)
	}
}

func TestFullMetaSeriesListsSeasonsAndEpisodesInOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/7":
			_, _ = io.WriteString(w, `{"name":"Serie","first_air_date":"2020-01-01","seasons":[{"season_number":2},{"season_number":1}]}`)
		case "/tv/7/season/1":
			if r.URL.Query().Get("language") != "da-DK" {
				t.Errorf("season language = %q, want da-DK", r.URL.Query().Get("language"))
			}
			_, _ = io.WriteString(w, `{"episodes":[
				{"episode_number":3,"name":"Tre","air_date":"2020-01-03"},
				{"episode_number":1,"name":"En","air_date":"2020-01-01"},
				{"episode_number":2,"name":"To","air_date":"2020-01-02"}
			]}`)
		case "/tv/7/season/2":
			_, _ = io.WriteString(w, `{"episodes":[
				{"episode_number":2,"name":"To","air_date":"2020-02-02"},
				{"episode_number":1,"name":"Et","air_date":"2020-02-01"}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	resolver := newTMDBResolver(server.URL, "test-token")
	meta, err := resolver.FullMeta(context.Background(), "series", "tmdb:7")
	if err != nil {
		t.Fatal(err)
	}
	videos, _ := meta["videos"].([]map[string]any)
	want := []struct {
		id              string
		season, episode int
	}{
		{"tmdb:7:1:1", 1, 1},
		{"tmdb:7:1:2", 1, 2},
		{"tmdb:7:1:3", 1, 3},
		{"tmdb:7:2:1", 2, 1},
		{"tmdb:7:2:2", 2, 2},
	}
	if len(videos) != len(want) {
		t.Fatalf("videos = %#v, want %d entries", videos, len(want))
	}
	for i, item := range want {
		if videos[i]["id"] != item.id || videos[i]["season"] != item.season || videos[i]["episode"] != item.episode {
			t.Fatalf("video %d = %#v, want %s S%dE%d", i, videos[i], item.id, item.season, item.episode)
		}
	}
}
