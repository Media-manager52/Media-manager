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

// newTeenKidsServer serves a kids profile with a teen library ("Unge") through
// the profile router, where the uden-unge URL lives. EMHE is only in the teen
// section; Rasmus Klump is in both.
func newTeenKidsServer(t *testing.T) *httptest.Server {
	t.Helper()
	mm, root := fixture(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs-kids.json")
	snapshotPath := filepath.Join(dir, "snapshot-kids.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]},
		{"id":"unge-film","name":"Film for unge","type":"movie","teen":true,"rows":[{"id":"unge-film-popular","name":"Populære"}]},
		{"id":"unge-serier","name":"Serier for unge","type":"series","teen":true,"rows":[{"id":"unge-serier-popular","name":"Populære"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"kids-movies-popular":[{"id":"tt0000001","type":"movie","name":"Rasmus Klump","releaseInfo":"2026"}],
		"unge-film-popular":[{"id":"tt0000001","type":"movie","name":"Rasmus Klump","releaseInfo":"2026"}],
		"unge-serier-popular":[{"id":"tt0388595","type":"series","name":"Extreme Makeover: Home Edition","releaseInfo":"2003"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mmServer := httptest.NewServer(mm.handler(t))
	t.Cleanup(mmServer.Close)
	cfg := config{KidsMode: true, AddonToken: testToken, PublicBaseURL: "https://kids.example.test", AltMountRoot: root, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}
	a := newAddon(cfg, newMediaManager(mmServer.URL, "owner-token", mmServer.Client()), cinemeta{})
	handler, err := newProfileHandler(nil, nil, a)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func manifestCatalogIDs(t *testing.T, body string) string {
	t.Helper()
	var manifest struct {
		Catalogs []map[string]any `json:"catalogs"`
	}
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, catalog := range manifest.Catalogs {
		ids = append(ids, catalog["id"].(string))
	}
	return strings.Join(ids, ",")
}

func TestNoTeenURLLeavesOutTheTeenSection(t *testing.T) {
	server := newTeenKidsServer(t)
	full := server.URL + "/" + testToken
	small := full + "/" + noTeenSegment

	_, body := get(t, full+"/manifest.json")
	if got := manifestCatalogIDs(t, body); !strings.Contains(got, "unge-film-popular") || !strings.Contains(got, "unge-serier-search") {
		t.Fatalf("full manifest catalogs=%s", got)
	}
	_, body = get(t, small+"/manifest.json")
	if got := manifestCatalogIDs(t, body); got != "kids-movies-popular,kids-movies-popular,kids-movies-search" {
		t.Fatalf("uden-unge manifest catalogs=%s", got)
	}

	// Teen rows are empty; a title also in a children's row stays there.
	if _, body = get(t, small+"/catalog/movie/unge-film-popular.json"); strings.Contains(body, "tt0000001") {
		t.Fatalf("teen row served: %s", body)
	}
	if _, body = get(t, small+"/catalog/movie/kids-movies-popular.json"); !strings.Contains(body, "tt0000001") {
		t.Fatalf("children's row lost its title: %s", body)
	}

	// A teen-only title plays on the full URL but not without Unge.
	if _, body = get(t, full+"/stream/series/tt0388595:5:13.json"); !strings.Contains(body, "/play/file-emhe/") {
		t.Fatalf("full streams: %s", body)
	}
	if _, body = get(t, small+"/stream/series/tt0388595:5:13.json"); !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("uden-unge streams: %s", body)
	}
	if response, _ := get(t, small+"/meta/series/tt0388595.json"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("uden-unge meta: %d", response.StatusCode)
	}

	// The Børn collection has no Unge tiles.
	_, body = get(t, small+"/collections.json")
	if !strings.Contains(body, `"mm-kids-movies"`) || strings.Contains(body, `"mm-unge-`) {
		t.Fatalf("uden-unge collections: %s", body)
	}
	if _, body = get(t, full+"/collections.json"); !strings.Contains(body, `"mm-unge-film"`) {
		t.Fatalf("full collections: %s", body)
	}

	// The setup page offers the URL.
	if _, body = get(t, full+"/configure"); !strings.Contains(body, "/"+noTeenSegment+"/manifest.json") {
		t.Fatalf("configure page lacks the uden-unge URL")
	}
}
