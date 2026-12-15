package stremio

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
		{"id":"streaming","name":"Streaming og kanaler","type":"series","rows":[
			{"id":"streaming-nyt-pa-drtv","name":"Nyt på DRTV"},
			{"id":"streaming-dr","name":"DR"},
			{"id":"streaming-tv-2","name":"TV 2"},
			{"id":"streaming-nyt-pa-netflix","name":"Nyt på Netflix"},
			{"id":"streaming-netflix","name":"Netflix"},
			{"id":"streaming-bbc","name":"BBC"}
		]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"streaming-nyt-pa-drtv":[{"id":"tt1","type":"series","name":"Borgen"}],
		"streaming-dr":[{"id":"tt1","type":"series","name":"Borgen"}],
		"streaming-tv-2":[{"id":"tt2","type":"series","name":"Badehotellet"}],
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
	if streaming.Folders[0].ID != "mm-hub-dr" || len(streaming.Folders[0].Sources) != 2 || streaming.Folders[0].Sources[0].Type != "Streaming og kanaler" {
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

func TestNuvioHubsHaveUniqueTabNames(t *testing.T) {
	cases := []struct {
		name       string
		configPath string
		specs      []streamingHubSpec
	}{
		{
			name:       "adult streaming hubs",
			configPath: filepath.Join("..", "..", "deploy", "stremio", "config", "catalogs.json"),
			specs:      streamingHubs,
		},
		{
			name:       "kids hubs",
			configPath: filepath.Join("..", "..", "deploy", "stremio", "config", "catalogs-kids.json"),
			specs:      kidsHubs,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cats, err := loadCatalogSet(tc.configPath)
			if err != nil {
				t.Fatalf("loadCatalogSet(%s): %v", tc.configPath, err)
			}
			for _, hub := range tc.specs {
				seenIDs := map[string]bool{}
				seenNames := map[string]string{}
				for _, rowID := range hub.rows {
					if seenIDs[rowID] {
						t.Fatalf("hub %s lists row %q twice", hub.id, rowID)
					}
					seenIDs[rowID] = true
					def, ok := cats.byID[rowID]
					if !ok {
						t.Fatalf("hub %s references unknown row %q", hub.id, rowID)
					}
					label := hubTabLabel(def)
					key := strings.ToLower(label)
					if prev, dup := seenNames[key]; dup {
						t.Fatalf("hub %s has duplicate tab label %q from rows %q and %q", hub.id, label, prev, rowID)
					}
					seenNames[key] = rowID
				}
			}
		})
	}
}

func TestHubCollectionDeduplicatesIdenticalTabLabels(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"a","name":"Danske serier","type":"series","rows":[{"id":"row-a","name":"DR"}]},
		{"id":"b","name":"Streaming","type":"series","rows":[{"id":"row-b","name":"dr"},{"id":"row-c","name":"Nyt på DRTV"}]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"row-a":[{"id":"tt1","type":"series","name":"Borgen"}],
		"row-b":[{"id":"tt2","type":"series","name":"Riget"}],
		"row-c":[{"id":"tt3","type":"series","name":"Høst"}]
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	a := newAddon(config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}, nil, cinemeta{})
	col, ok := a.hubCollection("test-hubs", "Streaming", []streamingHubSpec{
		{id: "hub-dr", title: "DR", rows: []string{"row-a", "row-b", "row-c"}},
	})
	if !ok || len(col.Folders) != 1 {
		t.Fatalf("expected 1 folder, got ok=%v col=%+v", ok, col)
	}
	got := col.Folders[0].Sources
	if len(got) != 2 || got[0].CatalogID != "row-a" || got[1].CatalogID != "row-c" {
		t.Fatalf("expected duplicate tab label to be dropped, got %+v", got)
	}
}

func TestCollectionsSkipRemoteArtworkWhenLocalArtIsComplete(t *testing.T) {
	dir := t.TempDir()
	state := t.TempDir()
	artDir := filepath.Join(state, "art")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"mm-danish-movies", "mm-wrestling-wwe", "mm-wrestling-aew", "mm-ufc"} {
		if err := os.WriteFile(filepath.Join(artDir, id+".jpg"), []byte("jpeg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	artJSON := `{
		"mm-danish-movies":{"hero":"https://image.tmdb.org/t/p/w1280/dk.jpg"},
		"mm-wrestling-wwe":{"hero":"https://image.tmdb.org/t/p/w1280/wwe.jpg"},
		"mm-wrestling-aew":{"hero":"https://image.tmdb.org/t/p/w1280/aew.jpg"},
		"mm-ufc":{"hero":"https://image.tmdb.org/t/p/w1280/ufc.jpg"}
	}`
	if err := os.WriteFile(filepath.Join(artDir, "art.json"), []byte(artJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"danish-movies","name":"Danske film","type":"movie","rows":[{"id":"dk-new","name":"Nye danske film","home":true}]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{"dk-new":[{"id":"tt1","type":"movie","name":"Druk"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var remoteCalls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteCalls.Add(1)
		http.Error(w, "unexpected remote artwork lookup: "+r.URL.Path, http.StatusInternalServerError)
	}))
	defer remote.Close()

	a := newAddon(config{
		AddonToken:      testToken,
		PublicBaseURL:   "https://stremio.example.test",
		UsenetStateDir:  state,
		CatalogConfig:   configPath,
		CatalogSnapshot: snapshotPath,
	}, nil, cinemeta{})
	a.tmdb = newTMDBResolver(remote.URL, "token")
	a.wrestling.wikiURL = remote.URL
	a.ufc.client = remote.Client()
	a.ufc.eventsURL = remote.URL
	a.ufc.artworkURL = remote.URL

	server := httptest.NewServer(a.routes())
	defer server.Close()
	response, body := get(t, server.URL+"/"+testToken+"/collections.json")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("collections status=%d body=%s", response.StatusCode, body)
	}
	if remoteCalls.Load() != 0 {
		t.Fatalf("expected 0 remote artwork calls when local art is complete, got %d", remoteCalls.Load())
	}
	if !strings.Contains(body, `"coverImageUrl":"https://stremio.example.test/`+testToken+`/art/mm-danish-movies.jpg"`) ||
		!strings.Contains(body, `"heroBackdropUrl":"https://image.tmdb.org/t/p/w1280/ufc.jpg"`) {
		t.Fatalf("expected local tile and hero art in collections: %s", body)
	}
}

func TestHubArtMissingFallsBackToDefaultTile(t *testing.T) {
	dir := t.TempDir()
	state := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[{"id":"a","name":"A","type":"series","rows":[{"id":"row-a","name":"A"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	art := filepath.Join(state, "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "mm-hub-have.jpg"), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", UsenetStateDir: state, CatalogConfig: configPath}, nil, cinemeta{})
	col, ok := a.hubCollection("test-hubs", "Test", []streamingHubSpec{
		{id: "mm-hub-have", title: "Have", rows: []string{"row-a"}},
		{id: "mm-hub-missing", title: "Missing", rows: []string{"row-a"}},
	})
	if !ok || len(col.Folders) != 2 {
		t.Fatalf("expected 2 hub folders, got ok=%v col=%+v", ok, col)
	}
	a.applyArt([]nuvioCollection{col})
	if col.Folders[0].CoverImageURL != "https://stremio.example.test/"+testToken+"/art/mm-hub-have.jpg" || col.Folders[0].CoverEmoji != "" || !col.Folders[0].HideTitle {
		t.Fatalf("hub with art=%+v", col.Folders[0])
	}
	if col.Folders[1].CoverImageURL != "" || col.Folders[1].CoverEmoji != "📺" {
		t.Fatalf("hub without art must keep the default tile: %+v", col.Folders[1])
	}

	// Without a public base URL the local art cannot be served, so the default
	// tile must stay.
	noURL := newAddon(config{AddonToken: testToken, UsenetStateDir: state, CatalogConfig: configPath}, nil, cinemeta{})
	col, ok = noURL.hubCollection("test-hubs", "Test", []streamingHubSpec{{id: "mm-hub-have", title: "Have", rows: []string{"row-a"}}})
	if !ok || len(col.Folders) != 1 {
		t.Fatalf("expected 1 hub folder, got ok=%v col=%+v", ok, col)
	}
	noURL.applyArt([]nuvioCollection{col})
	if col.Folders[0].CoverImageURL != "" || col.Folders[0].CoverEmoji != "📺" {
		t.Fatalf("hub with unusable art URL must keep the default tile: %+v", col.Folders[0])
	}
}

func TestCollectionsSurviveOversizedBrokenAndMissingArt(t *testing.T) {
	dir := t.TempDir()
	state := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"streaming","name":"Streaming og kanaler","type":"series","rows":[
			{"id":"streaming-nyt-pa-drtv","name":"Nyt på DRTV"},
			{"id":"streaming-dr","name":"DR"},
			{"id":"streaming-tv-2","name":"TV 2"},
			{"id":"streaming-nyt-pa-netflix","name":"Nyt på Netflix"},
			{"id":"streaming-netflix","name":"Netflix"}
		]}
	]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"streaming-nyt-pa-drtv":[{"id":"tt1","type":"series","name":"Borgen"}],
		"streaming-dr":[{"id":"tt1","type":"series","name":"Borgen"}],
		"streaming-tv-2":[{"id":"tt2","type":"series","name":"Badehotellet"}],
		"streaming-netflix":[{"id":"tt3","type":"series","name":"Stranger Things"}]
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	art := filepath.Join(state, "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	huge := append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{0x42}, 5<<20)...)
	if err := os.WriteFile(filepath.Join(art, "mm-hub-netflix.jpg"), huge, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(art, "missing-target.jpg"), filepath.Join(art, "mm-hub-dr.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(art, "mm-hub-tv2.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "art.json"), []byte(`{"mm-hub-netflix":`), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newAddon(config{
		AddonToken:      testToken,
		PublicBaseURL:   "https://stremio.example.test",
		UsenetStateDir:  state,
		CatalogConfig:   configPath,
		CatalogSnapshot: snapshotPath,
	}, nil, cinemeta{})
	server := httptest.NewServer(a.routes())
	defer server.Close()

	response, body := get(t, server.URL+"/"+testToken+"/collections.json")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("collections with broken art: %d %s", response.StatusCode, body)
	}
	var collections []nuvioCollection
	if err := json.Unmarshal([]byte(body), &collections); err != nil {
		t.Fatalf("unmarshal: %v (%s)", err, body)
	}
	if len(collections) != 2 || len(collections[1].Folders) != 3 {
		t.Fatalf("expected streaming collection with 3 hubs, got %s", body)
	}
	streaming := collections[1].Folders
	if streaming[0].ID != "mm-hub-dr" || streaming[0].CoverImageURL != "" || streaming[0].CoverEmoji != "📺" {
		t.Fatalf("broken symlink art must fall back to default tile: %+v", streaming[0])
	}
	if streaming[1].ID != "mm-hub-tv2" || streaming[1].CoverImageURL != "" || streaming[1].CoverEmoji != "📺" {
		t.Fatalf("directory art must fall back to default tile: %+v", streaming[1])
	}
	if streaming[2].ID != "mm-hub-netflix" || streaming[2].CoverImageURL != "https://stremio.example.test/"+testToken+"/art/mm-hub-netflix.jpg" || streaming[2].CoverEmoji != "" || !streaming[2].HideTitle {
		t.Fatalf("oversized art tile=%+v", streaming[2])
	}
}
