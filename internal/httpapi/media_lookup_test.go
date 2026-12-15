package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/catalog"
)

func TestPlaybackLooksUpOneExactLibraryIdentity(t *testing.T) {
	store := openHTTPTestStore(t)
	const player = "playback-test-token-0123456789abcdef"
	server, err := New(Config{OwnerToken: testOwnerToken, PlayerToken: player}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	for _, imdb := range []string{"tt0810001", "tt0810002"} {
		createMediaThroughAPI(t, api.URL, map[string]any{
			"kind": "movie", "title": imdb, "year": 2024, "search_immediately": false,
			"identities": []map[string]any{{"namespace": "imdb", "value": imdb, "state": "verified", "source": "test_metadata"}},
		}, 1)
	}
	for _, test := range []struct {
		query         string
		status, count int
	}{
		{"kind=movie&imdb_id=tt0810001", 200, 1},
		{"kind=series&imdb_id=tt0810001", 200, 0},
		{"kind=movie&imdb_id=tt0999999", 200, 0},
		{"kind=wrong&imdb_id=tt0810001", 400, 0},
		{"kind=movie&imdb_id=invalid", 400, 0},
	} {
		r := httptest.NewRequest("GET", "/api/v1/media?"+test.query, nil)
		r.Header.Set("Authorization", "Bearer "+player)
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, r)
		if w.Code != test.status {
			t.Fatalf("lookup %s: %d %s", test.query, w.Code, w.Body)
		}
		if w.Code == http.StatusOK {
			var body struct {
				Data []catalog.MediaItem `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Data) != test.count {
				t.Fatalf("lookup %s leaked unrelated media: %s err=%v", test.query, w.Body, err)
			}
		}
	}
}

func TestSearchMediaHTTP(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	for _, item := range []struct {
		title, imdb string
	}{
		{"Borgen", "tt0820001"},
		{"Aftenborg", "tt0820002"},
		{"Testfilmen", "tt0820003"},
	} {
		createMediaThroughAPI(t, api.URL, map[string]any{
			"kind": "movie", "title": item.title, "year": 2024, "search_immediately": false,
			"identities": []map[string]any{{"namespace": "imdb", "value": item.imdb, "state": "verified", "source": "test_metadata"}},
		}, 1)
	}
	get := func(query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/media?"+query, nil)
		r.Header.Set("Authorization", "Bearer "+testOwnerToken)
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, r)
		return w
	}
	w := get("q=borg&limit=6")
	if w.Code != http.StatusOK {
		t.Fatalf("search borg: %d %s", w.Code, w.Body)
	}
	var body struct {
		Data []catalog.MediaItem `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Data[0].Title != "Borgen" || body.Data[1].Title != "Aftenborg" {
		t.Fatalf("unexpected search order: %+v", body.Data)
	}
	if w := get("q=b"); w.Code != http.StatusOK {
		t.Fatalf("short search: %d %s", w.Code, w.Body)
	} else if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Data) != 0 {
		t.Fatalf("short search should be empty: %s err=%v", w.Body, err)
	}
	if w := get("q=" + strings.Repeat("a", 201)); w.Code != http.StatusBadRequest {
		t.Fatalf("overlong search: expected 400, got %d %s", w.Code, w.Body)
	}
}

func TestMediaLookupAcceptsTMDBAndIMDbBatches(t *testing.T) {
	store := openHTTPTestStore(t)
	const player = "lookup-test-token-0123456789abcdef"
	server, err := New(Config{OwnerToken: testOwnerToken, PlayerToken: player}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	movie := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "movie", "title": "Batch Movie", "year": 2024, "search_immediately": false,
		"identities": []map[string]any{
			{"namespace": "tmdb", "value": "810001", "state": "verified", "source": "test_metadata"},
			{"namespace": "imdb", "value": "tt0810001", "state": "verified", "source": "test_metadata"},
		},
	}, 1)
	series := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "series", "title": "Batch Series", "year": 2020, "search_immediately": false,
		"identities": []map[string]any{
			{"namespace": "tmdb", "value": "810002", "state": "verified", "source": "test_metadata"},
			{"namespace": "tvdb", "value": "810003", "state": "verified", "source": "test_metadata"},
		},
		"seasons": []map[string]any{{"number": 1, "search_immediately": false, "episodes": []map[string]any{{"number": 1}}}},
	}, 1)
	get := func(query string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/media?"+query, nil)
		request.Header.Set("Authorization", "Bearer "+player)
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		return response
	}
	decode := func(response *httptest.ResponseRecorder) []catalog.MediaItem {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("lookup status=%d body=%s", response.Code, response.Body)
		}
		var body struct {
			Data []catalog.MediaItem `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("lookup body=%s err=%v", response.Body, err)
		}
		return body.Data
	}
	if items := decode(get("imdb_ids=TT0810001,tt9999999")); len(items) != 1 || items[0].ID != movie.ID {
		t.Fatalf("IMDb batch=%+v, want only %s", items, movie.ID)
	}
	if items := decode(get("tmdb_ids=810002&imdb_ids=tt0810001")); len(items) != 2 {
		t.Fatalf("combined TMDB+IMDb batch=%+v, want both titles", items)
	} else {
		byID := map[string]catalog.MediaItem{}
		for _, item := range items {
			byID[item.ID.String()] = item
		}
		if byID[movie.ID.String()].ID != movie.ID || byID[series.ID.String()].ID != series.ID {
			t.Fatalf("combined TMDB+IMDb batch=%+v", items)
		}
	}
	tooManyIMDb := make([]string, 51)
	for index := range tooManyIMDb {
		tooManyIMDb[index] = fmt.Sprintf("tt%07d", index+1)
	}
	queries := []string{"imdb_ids=not-an-imdb-id", "imdb_ids=" + strings.Join(tooManyIMDb, ",")}
	tooManyTMDB := make([]string, 51)
	for index := range tooManyTMDB {
		tooManyTMDB[index] = fmt.Sprintf("81%04d", index+1)
	}
	queries = append(queries, "tmdb_ids="+strings.Join(tooManyTMDB, ","))
	for _, query := range queries {
		if response := get(query); response.Code != http.StatusBadRequest {
			t.Fatalf("invalid lookup %q status=%d body=%s", query, response.Code, response.Body)
		}
	}
}

func TestSearchMediaFiltersByKind(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	for _, item := range []struct {
		kind, title, imdb string
	}{
		{"movie", "Borgen", "tt0821001"},
		{"series", "Borggården", "tt0821002"},
	} {
		payload := map[string]any{
			"kind": item.kind, "title": item.title, "year": 2024, "search_immediately": false,
			"identities": []map[string]any{{"namespace": "imdb", "value": item.imdb, "state": "verified", "source": "test_metadata"}},
		}
		if item.kind == "series" {
			payload["identities"] = []map[string]any{
				{"namespace": "tvdb", "value": "821002", "state": "verified", "source": "test_metadata"},
				{"namespace": "imdb", "value": item.imdb, "state": "verified", "source": "test_metadata"},
			}
			payload["seasons"] = []map[string]any{{"number": 1, "search_immediately": false, "episodes": []map[string]any{{"number": 1}}}}
		}
		createMediaThroughAPI(t, api.URL, payload, 1)
	}
	get := func(query string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/media?"+query, nil)
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		return response
	}
	decode := func(response *httptest.ResponseRecorder) []catalog.MediaItem {
		t.Helper()
		if response.Code != http.StatusOK {
			t.Fatalf("search status=%d body=%s", response.Code, response.Body)
		}
		var body struct {
			Data []catalog.MediaItem `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	if items := decode(get("q=borg&kind=movie")); len(items) != 1 || items[0].Title != "Borgen" {
		t.Fatalf("movie search=%+v", items)
	}
	if items := decode(get("q=borg&kind=series")); len(items) != 1 || items[0].Title != "Borggården" {
		t.Fatalf("series search=%+v", items)
	}
	if response := get("q=borg&kind=wrong"); response.Code != http.StatusBadRequest {
		t.Fatalf("invalid kind status=%d body=%s", response.Code, response.Body)
	}
}
