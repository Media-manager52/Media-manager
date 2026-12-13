package stremio

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNuvioCollectionHasOneTilePerLibrary(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"danish-movies","name":"Danske film","type":"movie","rows":[{"id":"dk-new","name":"Nye danske film","home":true},{"id":"dk-comedy","name":"Komedier"},{"id":"dk-empty","name":"Tom"}]},
		{"id":"danish-series","name":"Danske serier","type":"series","rows":[{"id":"dks-new","name":"Nye serier"}]},
		{"id":"nothing","name":"Ingenting","type":"movie","rows":[{"id":"none","name":"Ingen"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"dk-new":[{"id":"tt1","type":"movie","name":"Druk"},{"id":"tt2","type":"movie","name":"Retfærdighedens ryttere"}],
		"dk-comedy":[{"id":"tt2","type":"movie","name":"Retfærdighedens ryttere"},{"id":"tt3","type":"movie","name":"Klovn"}],
		"dks-new":[{"id":"tt9","type":"series","name":"Borgen"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/find/tt1":
			_, _ = io.WriteString(w, `{"movie_results":[{"backdrop_path":"/druk.jpg"}],"tv_results":[]}`)
		case "/find/tt9":
			_, _ = io.WriteString(w, `{"movie_results":[],"tv_results":[{"backdrop_path":""}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdb.Close()
	cfg := config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}
	a := newAddon(cfg, nil, cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	server := httptest.NewServer(a.routes())
	defer server.Close()

	response, body := get(t, server.URL+"/"+testToken+"/collections.json")
	if response.StatusCode != 200 {
		t.Fatalf("collections: %d %s", response.StatusCode, body)
	}
	var collections []nuvioCollection
	// Biblioteker, then the Wrestling collection (TMDB is configured).
	if err := json.Unmarshal([]byte(body), &collections); err != nil || len(collections) != 2 || collections[1].ID != nuvioWrestlingCollectionID {
		t.Fatalf("collections=%s err=%v", body, err)
	}
	c := collections[0]
	if c.ID != nuvioCollectionID || c.Title != "Biblioteker" || !c.PinToTop || c.ViewMode != "TABBED_GRID" || len(c.Folders) != 2 {
		t.Fatalf("collection=%+v", c)
	}
	movies, series := c.Folders[0], c.Folders[1]
	if movies.Title != "Danske film" || movies.CoverImageURL != tmdbImageBase+"/druk.jpg" || movies.TileShape != "LANDSCAPE" {
		t.Fatalf("movie folder=%+v", movies)
	}
	if len(movies.Sources) != 2 || movies.Sources[0].CatalogID != "dk-new" || movies.Sources[1].CatalogID != "dk-comedy" || movies.Sources[0].AddonID != addonID || movies.Sources[0].Provider != "addon" {
		t.Fatalf("movie sources=%+v (empty rows must be left out)", movies.Sources)
	}
	if series.CoverImageURL != "" || series.CoverEmoji != "📺" || series.Sources[0].Type != "Danske serier" {
		t.Fatalf("series folder without backdrop=%+v", series)
	}

	// The manifest only lists rows the snapshot has, plus each library's search.
	_, body = get(t, server.URL+"/"+testToken+"/manifest.json")
	for _, want := range []string{`"id":"dk-new"`, `"id":"danish-movies-search"`, `"id":"danish-series-search"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("manifest lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"id":"dk-empty"`) || strings.Contains(body, `"id":"nothing-search"`) {
		t.Fatalf("manifest lists empty catalogs: %s", body)
	}

	// A library search covers all its rows once, and needs a query.
	_, body = get(t, server.URL+"/"+testToken+"/catalog/movie/danish-movies-search/search=r.json")
	// "r" matches Druk and Retfærdighedens ryttere (in two rows), not Klovn.
	if strings.Count(body, `"id":"tt2"`) != 1 || !strings.Contains(body, `"id":"tt1"`) || strings.Contains(body, `"id":"tt3"`) {
		t.Fatalf("library search: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/catalog/movie/danish-movies-search.json")
	if !strings.Contains(body, `"metas":[]`) {
		t.Fatalf("search without query: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/catalog/series/danish-movies-search/search=r.json")
	if strings.Contains(body, "tt2") {
		t.Fatalf("wrong type served: %s", body)
	}
}

func TestNuvioStreamingCollectionMapsPlatformHubs(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"danish-series","name":"Danske serier","type":"series","rows":[
			{"id":"danish-series-nyt-pa-drtv","name":"Nyt på DRTV"},
			{"id":"danish-series-dr","name":"DR"},
			{"id":"danish-series-tv-2","name":"TV 2"}
		]},
		{"id":"streaming","name":"Streaming","type":"series","rows":[
			{"id":"streaming-nyt-pa-netflix","name":"Nyt på Netflix"},
			{"id":"streaming-netflix","name":"Netflix"},
			{"id":"streaming-bbc","name":"BBC"}
		]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"danish-series-nyt-pa-drtv":[{"id":"tt1","type":"series","name":"Borgen"}],
		"danish-series-dr":[{"id":"tt1","type":"series","name":"Borgen"}],
		"danish-series-tv-2":[{"id":"tt2","type":"series","name":"Badehotellet"}],
		"streaming-netflix":[{"id":"tt3","type":"series","name":"Stranger Things"}]
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}
	a := newAddon(cfg, nil, cinemeta{})
	server := httptest.NewServer(a.routes())
	defer server.Close()

	response, body := get(t, server.URL+"/"+testToken+"/collections.json")
	if response.StatusCode != 200 {
		t.Fatalf("collections: %d %s", response.StatusCode, body)
	}
	var collections []nuvioCollection
	if err := json.Unmarshal([]byte(body), &collections); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, body)
	}
	if len(collections) != 2 || collections[1].ID != nuvioStreamingCollectionID || collections[1].Title != "Streaming" {
		t.Fatalf("expected Biblioteker + Streaming collections, got %s", body)
	}
	streaming := collections[1]
	if streaming.PinToTop || !streaming.FocusGlowEnabled || streaming.ViewMode != "TABBED_GRID" {
		t.Fatalf("streaming collection metadata=%+v", streaming)
	}
	// DR, TV 2, Netflix have populated rows; BBC is empty in snapshot so it must be omitted.
	if len(streaming.Folders) != 3 {
		t.Fatalf("expected 3 hubs, got %+v", streaming.Folders)
	}
	if streaming.Folders[0].ID != "mm-hub-dr" || len(streaming.Folders[0].Sources) != 2 || streaming.Folders[0].Sources[0].Type != "Danske serier" {
		t.Fatalf("DR hub=%+v", streaming.Folders[0])
	}
	if streaming.Folders[1].ID != "mm-hub-tv2" || len(streaming.Folders[1].Sources) != 1 {
		t.Fatalf("TV 2 hub=%+v", streaming.Folders[1])
	}
	if streaming.Folders[2].ID != "mm-hub-netflix" || len(streaming.Folders[2].Sources) != 1 || streaming.Folders[2].Sources[0].CatalogID != "streaming-netflix" {
		t.Fatalf("Netflix hub=%+v", streaming.Folders[2])
	}

	// Kids profile must never emit the adult Streaming hub collection.
	kidsCfg := cfg
	kidsCfg.KidsMode = true
	kids := newAddon(kidsCfg, nil, cinemeta{})
	kidsServer := httptest.NewServer(kids.routes())
	defer kidsServer.Close()
	_, kidsBody := get(t, kidsServer.URL+"/"+testToken+"/collections.json")
	if strings.Contains(kidsBody, nuvioStreamingCollectionID) {
		t.Fatalf("kids mode should not expose streaming hub collection: %s", kidsBody)
	}
}

func TestNuvioKidsHubsCollectionAndTeenFiltering(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs-kids.json")
	snapshotPath := filepath.Join(dir, "snapshot-kids.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"kids-kanaler","name":"Kanaler","type":"series","rows":[
			{"id":"kids-kanaler-ramasjang","name":"DR Ramasjang"}
		]},
		{"id":"kids-studier","name":"Studier","type":"movie","rows":[
			{"id":"kids-studier-disney","name":"Disney"}
		]},
		{"id":"unge-serier","name":"Serier for unge","type":"series","teen":true,"rows":[
			{"id":"unge-serier-dr-ultra","name":"DR Ultra"}
		]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"kids-kanaler-ramasjang":[{"id":"tt1","type":"series","name":"Børste"}],
		"kids-studier-disney":[{"id":"tt2","type":"movie","name":"Frost"}],
		"unge-serier-dr-ultra":[{"id":"tt3","type":"series","name":"Klassen"}]
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config{AddonToken: testToken, KidsMode: true, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}
	a := newAddon(cfg, nil, cinemeta{})
	server := httptest.NewServer(a.routes())
	defer server.Close()

	// Full kids profile gets Ramasjang, Disney and DR Ultra.
	_, body := get(t, server.URL+"/"+testToken+"/collections.json")
	var cols []nuvioCollection
	if err := json.Unmarshal([]byte(body), &cols); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, body)
	}
	if len(cols) != 2 || cols[1].ID != nuvioKidsHubsCollectionID || cols[1].Title != "Kanaler & Studier" {
		t.Fatalf("expected Børn + Kanaler & Studier, got %s", body)
	}
	if len(cols[1].Folders) != 3 || cols[1].Folders[0].ID != "mm-kidshub-ramasjang" || cols[1].Folders[1].ID != "mm-kidshub-disney" || cols[1].Folders[2].ID != "mm-kidshub-dr-ultra" {
		t.Fatalf("unexpected kids hubs: %+v", cols[1].Folders)
	}

	// The /uden-unge variant must strip teen-only DR Ultra while keeping Ramasjang and Disney.
	filtered := httptest.NewServer(newTeenFilter(a, a.routes()))
	defer filtered.Close()
	_, body = get(t, filtered.URL+"/"+testToken+"/collections.json")
	var youngCols []nuvioCollection
	if err := json.Unmarshal([]byte(body), &youngCols); err != nil {
		t.Fatalf("unmarshal uden-unge: %v (%s)", err, body)
	}
	if len(youngCols) != 2 || len(youngCols[1].Folders) != 2 {
		t.Fatalf("uden-unge should drop DR Ultra hub, got %s", body)
	}
	if strings.Contains(body, "mm-kidshub-dr-ultra") || strings.Contains(body, "unge-serier-dr-ultra") {
		t.Fatalf("uden-unge leaked teen hub: %s", body)
	}
}
