package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestLibraryPageHTTP(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken}, store)
	if err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	movie := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "movie", "title": "Biblioteksfilm", "year": 2024, "search_immediately": false,
		"identities": []map[string]any{{"namespace": "tmdb", "value": "830001", "state": "verified", "source": "test_metadata"}},
	}, 1)
	series := createMediaThroughAPI(t, api.URL, map[string]any{
		"kind": "series", "title": "Biblioteksserie", "year": 2021, "search_immediately": false,
		"identities": []map[string]any{{"namespace": "tvdb", "value": "830002", "state": "verified", "source": "test_metadata"}},
		"seasons":    []map[string]any{{"number": 1, "search_immediately": false, "episodes": []map[string]any{{"number": 1}}}},
	}, 1)
	get := func(query string) postgres.LibraryPage {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/v1/library?"+query, nil)
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("library %q status=%d body=%s", query, response.Code, response.Body)
		}
		var envelope struct {
			Data postgres.LibraryPage `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("library %q body=%s err=%v", query, response.Body, err)
		}
		return envelope.Data
	}
	page := get("sort=title")
	if page.Total != 2 || len(page.Items) != 2 || page.Unknown != 0 {
		t.Fatalf("all titles page=%+v", page)
	}
	if page.Items[0].ID != movie.ID || page.Items[1].ID != series.ID {
		t.Fatalf("Danish title order=%+v", page.Items)
	}
	if page.Items[0].Status == nil || page.Items[0].Status.InPlex || page.Items[0].Status.Missing != 1 {
		// The open workflow of a new title is missing its film.
		t.Fatalf("movie status=%+v", page.Items[0].Status)
	}
	if page.KindCounts.All != 2 || page.KindCounts.Movies != 1 || page.KindCounts.Series != 1 {
		t.Fatalf("kind counts=%+v", page.KindCounts)
	}
	filtered := get("kind=series&q=biblioteksserie&sort=year_desc")
	if filtered.Total != 1 || len(filtered.Items) != 1 || filtered.Items[0].ID != series.ID {
		t.Fatalf("series search=%+v", filtered)
	}
	missing := get("status=missing&sort=title")
	if missing.Total != 2 || len(missing.Items) != 2 {
		t.Fatalf("missing filter=%+v", missing)
	}
	paged := get("sort=title&limit=1&offset=1")
	if paged.Total != 2 || paged.Offset != 1 || len(paged.Items) != 1 || paged.Items[0].ID != series.ID {
		t.Fatalf("paged=%+v", paged)
	}
}

func TestLibraryRejectsInvalidParameters(t *testing.T) {
	server := catalogServer(t)
	for _, query := range []string{
		"q=" + strings.Repeat("a", 201),
		"kind=wrong",
		"status=wrong",
		"sort=wrong",
		"folder=not-a-uuid",
		"limit=0",
		"limit=201",
		"offset=-1",
	} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/library?"+query, nil)
		request.Header.Set("Authorization", "Bearer "+strings.Repeat("o", 32))
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid library query %q status=%d body=%s", query, response.Code, response.Body)
		}
	}
}
