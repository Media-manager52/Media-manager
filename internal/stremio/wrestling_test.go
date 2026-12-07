package stremio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The Wrestling rows merge TMDB discover (which lagged) with search, keep
// aired events of the promotion only, drop side shows, prefer IMDb ids, and
// the collection shows one tile per promotion with events and weekly shows.
func TestWrestlingRowsAndCollection(t *testing.T) {
	today := time.Now().UTC()
	date := func(days int) string { return today.AddDate(0, 0, days).Format("2006-01-02") }
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/discover/movie" && r.URL.Query().Get("with_companies") == "146598" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"title":"WWE Survivor Series: WarGames","poster_path":"/ss.jpg","backdrop_path":"/ssb.jpg","release_date":"` + date(-1) + `"},
				{"id":2,"title":"WWE Survivor Series - Countdown","poster_path":"/c.jpg","release_date":"` + date(-1) + `"},
				{"id":3,"title":"AAA Heroes Inmortales","poster_path":"/a.jpg","release_date":"` + date(-5) + `"},
				{"id":4,"title":"WWE Future Event","poster_path":"/f.jpg","release_date":"` + date(10) + `"},
				{"id":6,"title":"NXT Stand & Deliver","poster_path":"/n.jpg","backdrop_path":"/nb.jpg","release_date":"` + date(-30) + `"},
				{"id":7,"title":"WWE NXT Stand & Deliver","poster_path":"/n2.jpg","release_date":"` + date(-30) + `","popularity":99}]}`))
		case r.URL.Path == "/search/movie" && strings.HasPrefix(r.URL.Query().Get("query"), "WWE "):
			_, _ = w.Write([]byte(`{"results":[{"id":5,"title":"WWE Crown Jewel","poster_path":"/cj.jpg","backdrop_path":"/cjb.jpg","release_date":"` + date(-20) + `","overview":"Riyadh"}]}`))
		case r.URL.Path == "/movie/1":
			_, _ = w.Write([]byte(`{"title":"WWE Survivor Series: WarGames","release_date":"` + date(-1) + `","external_ids":{"imdb_id":"tt0000001"}}`))
		case r.URL.Path == "/movie/5":
			_, _ = w.Write([]byte(`{"title":"WWE Crown Jewel","release_date":"` + date(-20) + `","external_ids":{"imdb_id":null}}`))
		case strings.HasPrefix(r.URL.Path, "/find/"):
			_, _ = w.Write([]byte(`{"tv_results":[{"poster_path":"/raw.jpg","backdrop_path":"/rawb.jpg","first_air_date":"1993-01-11","overview":"Monday nights"}]}`))
		default:
			_, _ = w.Write([]byte(`{"results":[]}`))
		}
	}))
	defer tmdb.Close()
	a := newAddon(config{AddonToken: testToken}, nil, cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")

	get := func(path string) []map[string]any {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+path, nil))
		var body struct {
			Metas []map[string]any `json:"metas"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return body.Metas
	}
	events := get("/catalog/movie/wrestling-wwe-events.json")
	if len(events) != 3 || events[0]["id"] != "tt0000001" || events[1]["id"] != "tmdb:5" || events[1]["background"] != tmdbImageBase+"/cjb.jpg" || events[2]["id"] != "tmdb:6" {
		t.Fatalf("events=%v", events)
	}
	weekly := get("/catalog/series/wrestling-wwe-weekly.json")
	if len(weekly) != 3 || weekly[0]["id"] != "tt0185103" || weekly[0]["name"] != "WWE Raw" || weekly[0]["poster"] != "https://image.tmdb.org/t/p/w500/raw.jpg" {
		t.Fatalf("weekly=%v", weekly)
	}
	// The promotion's shelf (Nuvio Discover Type "WWE") answers the same
	// rows, with the titles under their own types.
	if shelf := get("/catalog/WWE/wrestling-wwe-weekly.json"); len(shelf) != 3 || shelf[0]["type"] != "series" {
		t.Fatalf("WWE shelf weekly=%v", shelf)
	}
	if shelf := get("/catalog/WWE/wrestling-wwe-events.json"); len(shelf) != 3 || shelf[0]["type"] != "movie" {
		t.Fatalf("WWE shelf events=%v", shelf)
	}
	for _, row := range a.wrestlingManifestRows() {
		if row["type"] != "WWE" && row["type"] != "AEW" {
			t.Fatalf("manifest row=%v", row)
		}
	}
	if more := get("/catalog/movie/wrestling-wwe-events/skip=60.json"); len(more) != 0 {
		t.Fatalf("skip page=%v", more)
	}
	collection, ok := a.wrestlingCollection(t.Context())
	if !ok || len(collection.Folders) != 2 || collection.Folders[0].Title != "WWE" || collection.Folders[0].CoverImageURL != tmdbImageBase+"/ssb.jpg" || len(collection.Folders[0].Sources) != 2 {
		t.Fatalf("collection=%+v", collection)
	}
	if source := collection.Folders[0].Sources[1]; source.Type != "WWE" || source.CatalogID != "wrestling-wwe-weekly" {
		t.Fatalf("WWE tab source=%+v", source)
	}
	kids := newAddon(config{AddonToken: testToken, KidsMode: true}, nil, cinemeta{})
	kids.tmdb = a.tmdb
	if _, ok := kids.wrestlingCollection(t.Context()); ok || len(kids.wrestlingManifestRows()) != 0 {
		t.Fatal("kids must not get wrestling")
	}
}
