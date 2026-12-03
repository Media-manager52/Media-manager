package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
