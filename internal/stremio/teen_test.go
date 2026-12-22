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
	return newTeenKidsServerWith(t, nil)
}

func newTeenKidsServerWith(t *testing.T, viewers *viewerStore) *httptest.Server {
	t.Helper()
	handler, err := newProfileHandler(viewers, nil, newTeenKidsAddon(t))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

// newTeenKidsAddon is the kids profile with a teen library ("Unge").
func newTeenKidsAddon(t *testing.T) *addon {
	t.Helper()
	mm, root := fixture(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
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
	return newAddon(cfg, newMediaManager(mmServer.URL, "owner-token", mmServer.Client()), cinemeta{})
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
	if got := manifestCatalogIDs(t, body); got != "kids-movies-popular,kids-movies-search" {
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

// A Børn viewer's own address never shows the teen section, even without the
// uden-unge path; an Unge viewer's own address always does.
func TestViewerProfileDecidesTheTeenSection(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	child, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	teen, err := viewers.add("Unge", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := viewers.add("Mor", "kids-ish", nil); err != ErrViewerInvalid {
		t.Fatalf("unknown profile accepted: %v", err)
	}
	server := newTeenKidsServerWith(t, viewers)
	childURL := server.URL + "/" + child.Token
	teenURL := server.URL + "/" + teen.Token

	_, body := get(t, childURL+"/manifest.json")
	if got := manifestCatalogIDs(t, body); got != "kids-movies-popular,kids-movies-search" {
		t.Fatalf("Børn manifest catalogs=%s", got)
	}
	if strings.Contains(body, testToken) {
		t.Fatalf("Børn manifest leaks the profile token")
	}
	if _, body = get(t, childURL+"/stream/series/tt0388595:5:13.json"); !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("Børn got a teen-only stream: %s", body)
	}
	if _, body = get(t, childURL+"/collections.json"); strings.Contains(body, `"mm-unge-`) {
		t.Fatalf("Børn collections: %s", body)
	}

	_, body = get(t, teenURL+"/manifest.json")
	if got := manifestCatalogIDs(t, body); !strings.Contains(got, "unge-film-popular") {
		t.Fatalf("Unge manifest catalogs=%s", got)
	}
	if _, body = get(t, teenURL+"/stream/series/tt0388595:5:13.json"); !strings.Contains(body, "/play/file-emhe/") || strings.Contains(body, testToken) {
		t.Fatalf("Unge streams: %s", body)
	}

	teenFile := teenURL + "/play/file-emhe/episode.mkv"
	if response, _ := get(t, teenFile); response.StatusCode != http.StatusOK {
		t.Fatalf("Unge playing a teen title: %d", response.StatusCode)
	}

	// Moving Unge to Børn takes effect at once; the adult profile cannot switch.
	if _, err := viewers.update("Unge", nil, nil, nil, nil, ptr("kids"), nil); err != nil {
		t.Fatal(err)
	}
	if _, body = get(t, teenURL+"/stream/series/tt0388595:5:13.json"); !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("switched viewer still gets teen streams: %s", body)
	}
	// An address the player kept from before the move is no way around it.
	if response, _ := get(t, teenFile); response.StatusCode != http.StatusNotFound {
		t.Fatalf("switched viewer still plays a teen title from an old address: %d", response.StatusCode)
	}
	if _, err := viewers.add("Far", "main", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := viewers.update("Far", nil, nil, nil, nil, ptr("kids"), nil); err != ErrViewerInvalid {
		t.Fatalf("adult switched to kids: %v", err)
	}
}

func manifestWithoutCatalogs(t *testing.T, body string) string {
	t.Helper()
	var manifest map[string]any
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatal(err)
	}
	delete(manifest, "catalogs")
	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestNoTeenURLKeepsEverythingElse(t *testing.T) {
	server := newTeenKidsServer(t)
	full := server.URL + "/" + testToken
	small := full + "/" + noTeenSegment

	_, fullBody := get(t, full+"/manifest.json")
	_, smallBody := get(t, small+"/manifest.json")
	if got, want := manifestWithoutCatalogs(t, smallBody), manifestWithoutCatalogs(t, fullBody); got != want {
		t.Fatalf("uden-unge changed the manifest beyond catalogs:\nfull:      %s\nuden-unge: %s", want, got)
	}

	if _, body := get(t, small+"/catalog/movie/kids-movies-popular.json"); !strings.Contains(body, "tt0000001") {
		t.Fatalf("children's row lost its title: %s", body)
	}
	if _, body := get(t, small+"/catalog/movie/kids-movies-search/search=rasmus.json"); !strings.Contains(body, "tt0000001") {
		t.Fatalf("children's search stopped working: %s", body)
	}
	// The title is in the children's catalog but not in the library, so the
	// no-teen URL offers no streams and no request.
	if _, body := get(t, small+"/stream/movie/tt0000001.json"); !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("children's title stream: %s", body)
	}
	response, body := get(t, small+"/nuvio-collections.json")
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Disposition") != `attachment; filename="nuvio-collections.json"` ||
		!strings.Contains(body, `"mm-kids-movies"`) || strings.Contains(body, `"mm-unge-`) {
		t.Fatalf("collection download: %d %q %s", response.StatusCode, response.Header.Get("Content-Disposition"), body)
	}
	if response, body := get(t, small+"/configure"); response.StatusCode != http.StatusOK || !strings.Contains(body, "/"+noTeenSegment+"/manifest.json") {
		t.Fatalf("configure page: %d %s", response.StatusCode, body)
	}
}

func TestNoTeenURLUnknownSubPathsAreNotFound(t *testing.T) {
	server := newTeenKidsServer(t)
	small := server.URL + "/" + testToken + "/" + noTeenSegment
	for _, path := range []string{"/does-not-exist", "/unknown/path", "/manifest.json/extra", "/catalog/unknown", "/stream/unknown"} {
		response, body := get(t, small+path)
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: got %d %s", path, response.StatusCode, body)
		}
	}
}

func TestKidsViewerCannotReachAdultRowsThroughNoTeenURL(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	child, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newTeenKidsServerWith(t, viewers)
	plain := server.URL + "/" + child.Token
	small := plain + "/" + noTeenSegment

	_, plainBody := get(t, plain+"/manifest.json")
	_, body := get(t, small+"/manifest.json")
	if manifestCatalogIDs(t, body) != manifestCatalogIDs(t, plainBody) {
		t.Fatalf("uden-unge manifest for a Børn viewer differs: %s", body)
	}
	if got := manifestCatalogIDs(t, body); strings.Contains(got, "unge-") || strings.Contains(got, "mm-") {
		t.Fatalf("Børn viewer reached non-children rows: %s", got)
	}
	for _, path := range []string{"/catalog/movie/mm-movies.json", "/catalog/series/mm-series.json", "/catalog/series/mm-series/search=matrix.json"} {
		if response, body := get(t, small+path); response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: %d %s", path, response.StatusCode, body)
		}
	}
	// The Matrix is in the library but in no Børn row.
	if _, body := get(t, small+"/stream/movie/tt0133093.json"); !strings.Contains(body, `"streams":[]`) {
		t.Fatalf("Børn viewer got an adult library stream: %s", body)
	}
	if _, body := get(t, small+"/catalog/movie/kids-movies-popular.json"); !strings.Contains(body, "tt0000001") {
		t.Fatalf("Børn row lost its title: %s", body)
	}
}

// The owner can add the teen section on the website while the addon runs.
// Børn must not see it before the next restart either.
func TestTeenSectionAddedWhileRunningStaysHiddenForBorn(t *testing.T) {
	kids := newTeenKidsAddon(t)
	withTeen := kids.cat()
	without := &catalogSet{byID: map[string]catalogDefinition{}}
	for _, library := range withTeen.libraries {
		if !library.Teen {
			without.libraries = append(without.libraries, library)
		}
	}
	for _, def := range withTeen.defs {
		if !strings.HasPrefix(def.ID, "unge-") {
			without.defs = append(without.defs, def)
			without.byID[def.ID] = def
		}
	}
	kids.catalogSet.Store(without)
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	child, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newProfileHandler(viewers, nil, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	manifest := func() string {
		_, body := get(t, server.URL+"/"+child.Token+"/manifest.json")
		return manifestCatalogIDs(t, body)
	}
	before := manifest()
	kids.catalogSet.Store(withTeen)
	if got := manifest(); got != before || strings.Contains(got, "unge-") {
		t.Fatalf("Børn sees the new teen section: %s", got)
	}
	if _, body := get(t, server.URL+"/"+child.Token+"/catalog/series/unge-serier-popular.json"); strings.Contains(body, "tt0388595") {
		t.Fatalf("Børn opened a teen row: %s", body)
	}
}

// Switched off in Katalogstudie, the teen section is still in the catalog
// Børn uses until the next build is done, many minutes later. Its titles must
// not come out in the open meanwhile.
func TestTeenSectionSwitchedOffStaysHiddenForBornUntilTheNextBuild(t *testing.T) {
	kids := newTeenKidsAddon(t)
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	child, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	teenager, err := viewers.add("Ida", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newProfileHandler(viewers, nil, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	// EMHE is only in the teen section; Rasmus Klump is in both.
	offered := func(viewer Viewer) bool {
		_, body := get(t, server.URL+"/"+viewer.Token+"/stream/series/tt0388595:5:13.json")
		return !strings.Contains(body, `"streams":[]`)
	}
	ownRow := func() bool {
		_, body := get(t, server.URL+"/"+child.Token+"/catalog/movie/kids-movies-popular.json")
		return strings.Contains(body, "tt0000001")
	}
	if !offered(teenager) || offered(child) || !ownRow() {
		t.Fatal("the fixture is not as expected")
	}
	for name, config := range map[string]string{
		"one teen library": `{"libraries":[
			{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]},
			{"id":"unge-film","name":"Film for unge","type":"movie","teen":true,"rows":[{"id":"unge-film-popular","name":"Populære"}]}]}`,
		"the whole section": `{"libraries":[
			{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]}]}`,
		"the teen row": `{"libraries":[
			{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]},
			{"id":"unge-serier","name":"Serier for unge","type":"series","teen":true,"rows":[{"id":"unge-serier-popular","name":"Populære","enabled":false}]}]}`,
	} {
		if err := os.WriteFile(kids.cfg.CatalogConfig, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		set, err := loadCatalogSet(kids.cfg.CatalogConfig)
		if err != nil {
			t.Fatal(err)
		}
		kids.catalogSet.Store(set)
		if offered(child) {
			t.Errorf("%s switched off: Børn is offered a title only teenagers may see", name)
		}
		if response, _ := get(t, server.URL+"/"+child.Token+"/play/file-emhe/episode.mkv"); response.StatusCode != http.StatusNotFound {
			t.Errorf("%s switched off: Børn plays a title only teenagers may see (%d)", name, response.StatusCode)
		}
		if !kids.teenOnlyTitles(child)["tt0388595"] {
			t.Errorf("%s switched off: Børn finds a title only teenagers may see on Min side", name)
		}
		if !ownRow() {
			t.Errorf("%s switched off: Børn lost a title of its own", name)
		}
	}
	// Without catalog settings there is no teen section to leave out.
	kids.catalogSet.Store(nil)
	if rows, folders, only := kids.teenSets(); len(rows)+len(folders)+len(only) != 0 {
		t.Fatalf("no catalog settings: %v %v %v", rows, folders, only)
	}
}
