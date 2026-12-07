package stremio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newKidsAddon serves the fixture library in kids mode. The kids snapshot
// holds the EMHE series (which the library has) and a movie the library
// lacks; The Matrix is in the library but not in the kids catalog.
func newKidsAddon(t *testing.T) (*httptest.Server, *fakeMM) {
	server, mm, _ := newKidsAddonWithService(t)
	return server, mm
}

func newKidsAddonWithService(t *testing.T) (*httptest.Server, *fakeMM, *addon) {
	t.Helper()
	mm, root := fixture(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs-kids.json")
	snapshotPath := filepath.Join(dir, "snapshot-kids.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]},
		{"id":"kids-series","name":"Børneserier","type":"series","rows":[{"id":"kids-series-popular","name":"Populære"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"kids-movies-popular":[{"id":"tt0000001","type":"movie","name":"Rasmus Klump","releaseInfo":"2026"}],
		"kids-series-popular":[{"id":"tt0388595","type":"series","name":"Extreme Makeover: Home Edition","releaseInfo":"2003"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mmServer := httptest.NewServer(mm.handler(t))
	t.Cleanup(mmServer.Close)
	cfg := config{KidsMode: true, AddonToken: testToken, PublicBaseURL: "https://kids.example.test", AltMountRoot: root, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}
	a := newAddon(cfg, newMediaManager(mmServer.URL, "owner-token", mmServer.Client()), cinemeta{})
	if a.share != nil || a.usenet != nil {
		t.Fatalf("kids addon has share=%v usenet=%v", a.share, a.usenet)
	}
	server := httptest.NewServer(a.routes())
	t.Cleanup(server.Close)
	return server, mm, a
}

func TestKidsManifestHasItsOwnIDAndOnlyKidsCatalogs(t *testing.T) {
	server, _ := newKidsAddon(t)
	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	var manifest struct {
		ID       string           `json:"id"`
		Name     string           `json:"name"`
		Catalogs []map[string]any `json:"catalogs"`
	}
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.ID != kidsAddonID || manifest.Name != "Media Manager Børn" {
		t.Fatalf("manifest id=%q name=%q", manifest.ID, manifest.Name)
	}
	ids := []string{}
	for _, catalog := range manifest.Catalogs {
		ids = append(ids, catalog["id"].(string))
	}
	if got := strings.Join(ids, ","); got != "kids-movies-popular,kids-series-popular,kids-movies-popular,kids-movies-search,kids-series-search" {
		t.Fatalf("catalogs=%s", got)
	}
}

func TestKidsAddonHidesLibraryCatalogsAndRequests(t *testing.T) {
	server, mm := newKidsAddon(t)
	for _, path := range []string{"/catalog/movie/mm-movies.json", "/catalog/series/mm-series/search=matrix.json", "/request/movie/tt0133093"} {
		if response, body := get(t, server.URL+"/"+testToken+path); response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, response.StatusCode, body)
		}
	}
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/"+testToken+"/request/movie/tt0000001", nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusNotFound || len(mm.created) != 0 {
		t.Fatalf("request POST: %d created=%v", response.StatusCode, mm.created)
	}
	// Search stays inside the kids catalogs.
	_, body := get(t, server.URL+"/"+testToken+"/catalog/movie/kids-movies-search/search=rasmus.json")
	if !strings.Contains(body, `"id":"tt0000001"`) {
		t.Fatalf("kids search: %s", body)
	}
}

func TestKidsStreamsOnlyForKidsCatalogTitles(t *testing.T) {
	server, mm := newKidsAddon(t)

	// In the library, not in the kids catalog: nothing, and Media Manager is
	// never asked about it.
	_, body := get(t, server.URL+"/"+testToken+"/stream/movie/tt0133093.json")
	if body != `{"streams":[]}`+"\n" && !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("matrix streams: %s", body)
	}
	if mm.detailReads != 0 {
		t.Fatalf("Media Manager was asked about a title outside the kids catalog")
	}
	// A TMDB-only id can never be in the kids catalog.
	_, body = get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:603.json")
	if !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("tmdb streams: %s", body)
	}

	// In the kids catalog and the library: the verified file plays.
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:5:13.json")
	if !strings.Contains(body, "https://kids.example.test/"+testToken+"/play/file-emhe/") {
		t.Fatalf("episode streams: %s", body)
	}

	// In the kids catalog but not the library: no request button.
	_, body = get(t, server.URL+"/"+testToken+"/stream/movie/tt0000001.json")
	if strings.Contains(body, "Request") || strings.Contains(body, "/request/") || !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("missing kids movie: %s", body)
	}
}

func TestKidsCollectionPointsAtTheKidsAddon(t *testing.T) {
	server, _ := newKidsAddon(t)
	_, body := get(t, server.URL+"/"+testToken+"/collections.json")
	var collections []nuvioCollection
	if err := json.Unmarshal([]byte(body), &collections); err != nil || len(collections) != 1 {
		t.Fatalf("collections=%s err=%v", body, err)
	}
	response, file := get(t, server.URL+"/"+testToken+"/nuvio-collections.json")
	if file != body || response.Header.Get("Content-Disposition") != `attachment; filename="nuvio-collections.json"` {
		t.Fatalf("download: %q %s", response.Header.Get("Content-Disposition"), file)
	}
	c := collections[0]
	if c.ID != nuvioKidsCollectionID || c.Title != "Børn" || len(c.Folders) != 2 {
		t.Fatalf("collection=%+v", c)
	}
	for _, folder := range c.Folders {
		for _, source := range folder.Sources {
			if source.AddonID != kidsAddonID {
				t.Fatalf("folder %q source addon=%q", folder.Title, source.AddonID)
			}
		}
	}
}
