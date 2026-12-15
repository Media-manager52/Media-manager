package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestMediaTitleMatchesHTTP(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	movie := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "movie", "title": "Spider-Man", "year": 2002, "search_immediately": false,
		"identities": []map[string]any{{"namespace": "imdb", "value": "tt0840001", "state": "verified", "source": "test_metadata"}},
	}, 1)
	duneMovie := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "movie", "title": "Dune", "year": 2021, "search_immediately": false,
		"identities": []map[string]any{{"namespace": "imdb", "value": "tt0840002", "state": "verified", "source": "test_metadata"}},
	}, 1)
	duneSeries := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "series", "title": "Dune", "year": 2021, "search_immediately": false,
		"identities": []map[string]any{
			{"namespace": "tvdb", "value": "840003", "state": "verified", "source": "test_metadata"},
			{"namespace": "imdb", "value": "tt0840003", "state": "verified", "source": "test_metadata"},
		},
		"seasons": []map[string]any{{"number": 1, "search_immediately": false, "episodes": []map[string]any{{"number": 1}}}},
	}, 1)
	post := func(payload any) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/v1/media/title-matches", bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		return response
	}
	response := post(map[string]any{"kind": "movie", "guesses": []map[string]any{
		{"title": "spider man", "year": 2002},
		{"title": "dune", "year": 2021},
		{"title": "spider man", "year": 2003},
		{"title": "dune"},
	}})
	if response.Code != http.StatusOK {
		t.Fatalf("title matches status=%d body=%s", response.Code, response.Body)
	}
	var envelope struct {
		Data []postgres.MediaTitleMatch `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("title matches body=%s err=%v", response.Body, err)
	}
	if len(envelope.Data) != 4 {
		t.Fatalf("got %d results: %s", len(envelope.Data), response.Body)
	}
	if envelope.Data[0].Media == nil || envelope.Data[0].Media.ID != movie.ID {
		t.Fatalf("spider match=%+v want %s", envelope.Data[0], movie.ID)
	}
	if envelope.Data[1].Media == nil || envelope.Data[1].Media.ID != duneMovie.ID || envelope.Data[1].Media.Kind != "movie" {
		t.Fatalf("dune movie match=%+v want %s", envelope.Data[1], duneMovie.ID)
	}
	if envelope.Data[2].Media != nil {
		t.Fatalf("unexpected match: %+v", envelope.Data)
	}
	if envelope.Data[3].Media == nil || envelope.Data[3].Media.ID != duneMovie.ID {
		t.Fatalf("unambiguous dune match=%+v want %s (not the series)", envelope.Data[3], duneMovie.ID)
	}
	seriesResponse := post(map[string]any{"kind": "series", "guesses": []map[string]any{{"title": "dune", "year": 2021}}})
	if seriesResponse.Code != http.StatusOK {
		t.Fatalf("series matches status=%d body=%s", seriesResponse.Code, seriesResponse.Body)
	}
	if err := json.Unmarshal(seriesResponse.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data) != 1 || envelope.Data[0].Media == nil || envelope.Data[0].Media.ID != duneSeries.ID {
		t.Fatalf("series match=%+v want %s", envelope.Data, duneSeries.ID)
	}
	tooMany := make([]map[string]any, 51)
	for index := range tooMany {
		tooMany[index] = map[string]any{"title": fmt.Sprintf("film %d", index)}
	}
	for name, payload := range map[string]any{
		"invalid kind":       map[string]any{"kind": "book", "guesses": []map[string]any{{"title": "dune"}}},
		"missing guesses":    map[string]any{"kind": "movie"},
		"empty guesses":      map[string]any{"kind": "movie", "guesses": []map[string]any{}},
		"too many guesses":   map[string]any{"kind": "movie", "guesses": tooMany},
		"empty title":        map[string]any{"kind": "movie", "guesses": []map[string]any{{"title": "   "}}},
		"overlong title":     map[string]any{"kind": "movie", "guesses": []map[string]any{{"title": strings.Repeat("a", 201)}}},
		"invalid year":       map[string]any{"kind": "movie", "guesses": []map[string]any{{"title": "dune", "year": 1700}}},
		"unknown body field": map[string]any{"kind": "movie", "guesses": []map[string]any{{"title": "dune"}}, "extra": true},
	} {
		if bad := post(payload); bad.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d body=%s", name, bad.Code, bad.Body)
		}
	}
}
