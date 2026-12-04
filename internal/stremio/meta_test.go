package stremio

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const hindsgavlCinemeta = `{"meta":{"id":"tt30579835","type":"series","name":"Jul på Hindsgavl","moviedb_id":241016,"poster":"https://example.test/p.jpg",
"videos":[{"id":"tt30579835:1:1","season":1,"episode":1,"released":"2023-12-06T00:00:00.000Z"}]}}`

const hindsgavlTVDBEpisodes = `{"data":{"episodes":[
{"seasonNumber":1,"number":1,"name":"Andesteg til 100 gæster","aired":"2023-12-06","runtime":39},
{"seasonNumber":1,"number":2,"name":"Juletræet med sin pynt","aired":"2023-12-13","overview":"Der er travlhed på slottet.","runtime":40},
{"seasonNumber":1,"number":3,"name":"Den store aften","aired":"2023-12-20","runtime":40},
{"seasonNumber":0,"number":1,"name":"Special","aired":"2024-01-01"},
{"seasonNumber":2,"number":1,"name":"Når træet bliver tændt","aired":"2026-11-12","runtime":39},
{"seasonNumber":2,"number":2,"name":"TBA","aired":"2026-11-19","overview":"TBA","runtime":null},
{"seasonNumber":2,"number":3,"name":"TBA","aired":null}
]},"links":{"next":null}}`

func newMetaTestAddon(t *testing.T, cinemetaBody string, tvdbEpisodes string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	tvdbCalls := &atomic.Int32{}
	tvdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/login":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"apikey":"tvdb-key"`) {
				http.Error(w, "bad key", http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"status":"success","data":{"token":"tok"}}`)
		case r.Header.Get("Authorization") != "Bearer tok":
			http.Error(w, "no token", http.StatusUnauthorized)
		case r.URL.Path == "/search/remoteid/tt30579835":
			tvdbCalls.Add(1)
			_, _ = io.WriteString(w, `{"data":[{"series":{"id":443062}}]}`)
		case r.URL.Path == "/search/remoteid/tt0000001":
			tvdbCalls.Add(1)
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.URL.Path == "/series/443062/episodes/official":
			_, _ = io.WriteString(w, tvdbEpisodes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tvdb.Close)
	cinemetaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt30579835.json":
			if cinemetaBody == "" {
				http.Error(w, "down", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, cinemetaBody)
		case "/meta/series/tt0000001.json":
			_, _ = io.WriteString(w, `{"meta":{"id":"tt0000001","name":"Unknown","videos":[{"id":"tt0000001:1:1","season":1,"episode":1}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cinemetaServer.Close)
	cfg := config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", TVDBBaseURL: tvdb.URL, TVDBKey: "tvdb-key"}
	a := newAddon(cfg, newMediaManager("http://127.0.0.1:1", "owner-token", http.DefaultClient), cinemeta{base: cinemetaServer.URL, client: cinemetaServer.Client()})
	server := httptest.NewServer(a.routes())
	t.Cleanup(server.Close)
	return server, tvdbCalls
}

func fetchMeta(t *testing.T, server *httptest.Server, id string) (int, map[string]any) {
	t.Helper()
	response, err := http.Get(server.URL + "/" + testToken + "/meta/series/" + id + ".json")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope struct {
		Meta map[string]any `json:"meta"`
	}
	_ = json.NewDecoder(response.Body).Decode(&envelope)
	return response.StatusCode, envelope.Meta
}

func episodeIDs(meta map[string]any) []string {
	ids := []string{}
	for _, raw := range meta["videos"].([]any) {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	return ids
}

func TestSeriesMetaAddsEpisodesOnlyTVDBHas(t *testing.T) {
	server, tvdbCalls := newMetaTestAddon(t, hindsgavlCinemeta, hindsgavlTVDBEpisodes)
	status, meta := fetchMeta(t, server, "tt30579835")
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	got := strings.Join(episodeIDs(meta), " ")
	want := "tt30579835:1:1 tt30579835:1:2 tt30579835:1:3 tt30579835:2:1 tt30579835:2:2"
	if got != want {
		t.Fatalf("episodes = %s, want %s (no special, no undated episode)", got, want)
	}
	if meta["name"] != "Jul på Hindsgavl" || meta["moviedb_id"] != float64(241016) || meta["poster"] == nil {
		t.Fatalf("Cinemeta fields not passed through: %v", meta)
	}
	videos := meta["videos"].([]any)
	second := videos[1].(map[string]any)
	if second["name"] != "Juletræet med sin pynt" || second["overview"] != "Der er travlhed på slottet." || second["released"] != "2023-12-13T00:00:00.000Z" || second["runtime"] != "40 min" {
		t.Fatalf("S01E02 = %v", second)
	}
	tba := videos[4].(map[string]any)
	if tba["name"] != "Afsnit 2" || tba["overview"] != nil {
		t.Fatalf("TBA episode should get a plain name and no overview: %v", tba)
	}
	// Cached: the second open makes no TVDB call.
	fetchMeta(t, server, "tt30579835")
	if calls := tvdbCalls.Load(); calls != 1 {
		t.Fatalf("TVDB searched %d times, want 1 (cached)", calls)
	}
}

func TestSeriesMetaFailsOverWhenCinemetaIsDown(t *testing.T) {
	server, _ := newMetaTestAddon(t, "", hindsgavlTVDBEpisodes)
	status, _ := fetchMeta(t, server, "tt30579835")
	if status == http.StatusOK || status == http.StatusNotFound {
		t.Fatalf("status %d, want a failure that makes the app try its next meta addon", status)
	}
}

func TestSeriesMetaPassesThroughTitlesTVDBDoesNotKnow(t *testing.T) {
	server, _ := newMetaTestAddon(t, hindsgavlCinemeta, hindsgavlTVDBEpisodes)
	status, meta := fetchMeta(t, server, "tt0000001")
	if status != http.StatusOK || strings.Join(episodeIDs(meta), " ") != "tt0000001:1:1" {
		t.Fatalf("status %d meta %v", status, meta)
	}
}

func TestMetaRejectsEpisodeAndInvalidIdentifiers(t *testing.T) {
	server, _ := newMetaTestAddon(t, hindsgavlCinemeta, hindsgavlTVDBEpisodes)
	for _, path := range []string{"/meta/channel/tt30579835.json", "/meta/movie/not-an-id.json", "/meta/series/tmdb:0.json", "/meta/series/tt30579835:1:1.json"} {
		response, err := http.Get(server.URL + "/" + testToken + path)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", path, response.StatusCode)
		}
	}
}

func TestManifestAlwaysDeclaresMovieAndSeriesMeta(t *testing.T) {
	for _, withTVDB := range []bool{true, false} {
		cfg := config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test"}
		if withTVDB {
			cfg.TVDBBaseURL, cfg.TVDBKey = "https://tvdb.example.test", "key"
		}
		a := newAddon(cfg, newMediaManager("http://127.0.0.1:1", "owner-token", http.DefaultClient), cinemeta{})
		recorder := httptest.NewRecorder()
		a.routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+testToken+"/manifest.json", nil))
		has := strings.Contains(recorder.Body.String(), `"name":"meta"`)
		if !has || !strings.Contains(recorder.Body.String(), `"types":["movie","series"]`) || !strings.Contains(recorder.Body.String(), `"idPrefixes":["tt","tmdb:"]`) {
			t.Fatalf("withTVDB=%v: manifest meta resource = %v", withTVDB, has)
		}
	}
}

func TestMetaWorksWithoutTVDBAndCachesMoviesAndSeriesSeparately(t *testing.T) {
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.URL.Path, "/movie/") {
			io.WriteString(w, `{"meta":{"name":"Movie","description":"Details"}}`)
		} else {
			io.WriteString(w, `{"meta":{"name":"Series","videos":[{"id":"tt0000001:1:1","season":1,"episode":1}]}}`)
		}
	}))
	defer provider.Close()
	a := newAddon(config{AddonToken: testToken}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	for range 2 {
		for _, kind := range []string{"movie", "series"} {
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/"+kind+"/tt0000001.json", nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"type":"`+kind+`"`) || !strings.Contains(w.Body.String(), `"id":"tt0000001"`) {
				t.Fatalf("%s: %d %s", kind, w.Code, w.Body)
			}
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("provider calls=%d, want one per media type", calls.Load())
	}
}

func TestTMDBMetadataFallbackPreservesRequestedIDsAndSeasonNumbers(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing TMDB token")
		}
		switch r.URL.Path {
		case "/find/tt0000001":
			io.WriteString(w, `{"movie_results":[{"id":1}],"tv_results":[{"id":1}]}`)
		case "/movie/1":
			io.WriteString(w, `{"title":"Movie fallback","release_date":"2026-01-01","poster_path":"/movie.jpg","runtime":90,"genres":[{"name":"Family"}]}`)
		case "/tv/1":
			io.WriteString(w, `{"name":"Series fallback","first_air_date":"2026-01-01","seasons":[{"season_number":2},{"season_number":1}]}`)
		case "/tv/1/season/1":
			io.WriteString(w, `{"episodes":[{"episode_number":1,"name":"One","air_date":"2026-01-01"}]}`)
		case "/tv/1/season/2":
			io.WriteString(w, `{"episodes":[{"episode_number":3,"name":"Three","air_date":"2026-02-01"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	a := newAddon(config{AddonToken: testToken, TMDBBaseURL: provider.URL, TMDBToken: "test-token"}, nil, cinemeta{})
	for _, id := range []string{"tt0000001", "tmdb:1"} {
		for _, kind := range []string{"movie", "series"} {
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/"+kind+"/"+id+".json", nil))
			var result struct {
				Meta map[string]any `json:"meta"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || result.Meta["id"] != id || result.Meta["type"] != kind {
				t.Fatalf("%s %s: %d %s", kind, id, w.Code, w.Body)
			}
			if kind == "series" && strings.Join(episodeIDs(result.Meta), " ") != id+":1:1 "+id+":2:3" {
				t.Fatalf("episode IDs %v", episodeIDs(result.Meta))
			}
		}
	}
}

func TestAddMissingEpisodesNeverFillsHolesOrRenumbers(t *testing.T) {
	now := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	video := func(season, episode int, released string) any {
		return map[string]any{"id": "tt1", "season": float64(season), "episode": float64(episode), "released": released + "T00:00:00.000Z"}
	}
	// IMDb files the show by year; TVDB by number. Nothing may be added.
	byYear := map[string]any{"videos": []any{video(2019, 1, "2019-01-01"), video(2019, 2, "2019-01-08"), video(2020, 1, "2020-01-01")}}
	tvdb := []tvdbEpisode{{Season: 1, Number: 1, Aired: "2019-01-01"}, {Season: 1, Number: 2, Aired: "2019-01-08"}, {Season: 2, Number: 1, Aired: "2020-01-01"}, {Season: 3, Number: 1, Aired: "2021-01-01"}}
	if added := addMissingEpisodes(byYear, "tt1", tvdb, now); added != 0 {
		t.Fatalf("year-numbered show got %d TVDB episodes", added)
	}
	// A hole inside Cinemeta's list (E2) stays a hole; only E4 past the end is added.
	holes := map[string]any{"videos": []any{video(1, 1, "2020-01-01"), video(1, 3, "2020-01-15")}}
	tvdb = []tvdbEpisode{{Season: 1, Number: 1, Aired: "2020-01-01"}, {Season: 1, Number: 2, Aired: "2020-01-08"}, {Season: 1, Number: 3, Aired: "2020-01-15"}, {Season: 1, Number: 4, Aired: "2020-01-22"}, {Season: 1, Number: 5, Aired: "2028-01-01"}}
	if added := addMissingEpisodes(holes, "tt1", tvdb, now); added != 1 {
		t.Fatalf("added %d, want only S01E04 (E2 is a hole, E5 is years away)", added)
	}
	// TVDB counts cartoon segments as episodes: same numbers, different days.
	// Its extra "episodes" past IMDb's last are segments, not new episodes.
	segments := map[string]any{"videos": []any{video(1, 1, "2023-01-01"), video(1, 2, "2023-01-08"), video(1, 3, "2023-01-15"), video(1, 4, "2023-01-22")}}
	tvdb = []tvdbEpisode{{Season: 1, Number: 1, Aired: "2023-01-01"}, {Season: 1, Number: 2, Aired: "2023-01-01"}, {Season: 1, Number: 3, Aired: "2023-01-08"}, {Season: 1, Number: 4, Aired: "2023-01-08"}, {Season: 1, Number: 5, Aired: "2023-01-15"}, {Season: 1, Number: 6, Aired: "2023-01-15"}}
	if added := addMissingEpisodes(segments, "tt1", tvdb, now); added != 0 {
		t.Fatalf("segment-numbered show got %d TVDB episodes", added)
	}
	// A new season that aired before IMDb's last episode is a numbering
	// difference, not a season IMDb is missing.
	early := map[string]any{"videos": []any{video(1, 1, "2020-01-01"), video(1, 2, "2024-06-01")}}
	tvdb = []tvdbEpisode{{Season: 1, Number: 1, Aired: "2020-01-01"}, {Season: 1, Number: 2, Aired: "2024-06-01"}, {Season: 2, Number: 1, Aired: "2021-01-01"}}
	if added := addMissingEpisodes(early, "tt1", tvdb, now); added != 0 {
		t.Fatalf("season dated before IMDb's last episode was added (%d)", added)
	}
}

// Cinemeta names Danish titles in English; the title page shows the original
// name the catalog rows and the search use, and leaves other titles alone.
func TestMetaShowsNordicOriginalName(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt2960144.json":
			io.WriteString(w, `{"meta":{"name":"Seaside Hotel","videos":[]}}`)
		case "/meta/series/tt1520211.json":
			io.WriteString(w, `{"meta":{"name":"Squid Game","videos":[]}}`)
		case "/find/tt2960144":
			io.WriteString(w, `{"tv_results":[{"name":"Seaside Hotel","original_name":"Badehotellet","original_language":"da","first_air_date":"2013-01-06"}]}`)
		case "/find/tt1520211":
			io.WriteString(w, `{"tv_results":[{"name":"Squid Game","original_name":"오징어 게임","original_language":"ko","first_air_date":"2021-09-17"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	a := newAddon(config{AddonToken: testToken}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	a.tmdb = newTMDBResolver(provider.URL, "token")
	for id, want := range map[string]string{"tt2960144": `"name":"Badehotellet"`, "tt1520211": `"name":"Squid Game"`} {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/series/"+id+".json", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %d %s", id, w.Code, w.Body)
		}
	}
}
