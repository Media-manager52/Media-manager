package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var contractSemver = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func TestManifestContractMainProfile(t *testing.T) {
	mm, root := fixture(t)
	server, a := newTestAddon(t, mm, root)

	manifest, _ := fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	validateManifestContract(t, manifest)
	ids := contractCatalogIDs(t, manifest)
	for _, want := range []string{"mm-movies", "mm-series"} {
		if !ids[want] {
			t.Errorf("main manifest catalogs missing %q: %v", want, ids)
		}
	}

	// The same profile through a personal viewer link.
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	viewer, err := viewers.add("Voksen", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newProfileHandler(viewers, nil, a)
	if err != nil {
		t.Fatal(err)
	}
	viewerServer := httptest.NewServer(handler)
	t.Cleanup(viewerServer.Close)
	personal, _ := fetchManifest(t, viewerServer.URL+"/"+viewer.Token+"/manifest.json")
	validateManifestContract(t, personal)
	ids = contractCatalogIDs(t, personal)
	for _, want := range []string{"mm-movies", "mm-series"} {
		if !ids[want] {
			t.Errorf("personal main manifest catalogs missing %q: %v", want, ids)
		}
	}
}

func TestManifestContractKidsTeenAndPersonalViewerProfiles(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	kidsViewer, err := viewers.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	teenViewer, err := viewers.add("Unge", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newTeenKidsServerWith(t, viewers)

	// The owner's kids-profile link keeps the teen section, but never exposes
	// the adult libraries.
	kidsProfileManifest, _ := fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	validateManifestContract(t, kidsProfileManifest)
	assertManifestOmitsCatalogs(t, kidsProfileManifest, "mm-movies", "mm-series", "share-movie", "share-series")

	// A Børn viewer link leaves out the teen section as well.
	kidsManifest, _ := fetchManifest(t, server.URL+"/"+kidsViewer.Token+"/manifest.json")
	validateManifestContract(t, kidsManifest)
	assertManifestOmitsCatalogs(t, kidsManifest, "mm-movies", "mm-series", "share-movie", "share-series", "unge-film-popular", "unge-serier-popular")

	teenManifest, _ := fetchManifest(t, server.URL+"/"+teenViewer.Token+"/manifest.json")
	validateManifestContract(t, teenManifest)
	assertManifestOmitsCatalogs(t, teenManifest, "mm-movies", "mm-series", "share-movie", "share-series")

	kidsIDs := contractCatalogIDs(t, kidsManifest)
	teenIDs := contractCatalogIDs(t, teenManifest)
	for id := range kidsIDs {
		if !teenIDs[id] {
			t.Errorf("kids catalog %q is not listed for the teen profile; kids=%v teen=%v", id, kidsIDs, teenIDs)
		}
	}
}

func TestManifestContractMinListeOnlyWhenProfileHasTitles(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	adult, err := viewers.add("Voksen", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := viewers.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	kids := newTeenKidsAddon(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, nil, kids)

	read := func(wantListe bool, token, who string) {
		t.Helper()
		manifest, _ := fetchManifest(t, server.URL+"/"+token+"/manifest.json")
		validateManifestContract(t, manifest)
		if got := contractCatalogIDs(t, manifest)[watchlistCatalogID]; got != wantListe {
			t.Errorf("%s: Min liste listed = %v, want %v (catalogs %v)", who, got, wantListe, contractCatalogIDs(t, manifest))
		}
	}
	read(false, adult.Token, "adult empty")
	read(false, child.Token, "Børn empty")

	if err := list.Add(context.Background(), adult.ID, WatchItem{IMDb: "tt0133093", Kind: "movie", Title: "The Matrix", Year: 1999}); err != nil {
		t.Fatal(err)
	}
	read(true, adult.Token, "adult with a title")
	read(false, child.Token, "Børn still empty")

	if err := list.Add(context.Background(), child.ID, WatchItem{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026}); err != nil {
		t.Fatal(err)
	}
	read(true, child.Token, "Børn with a title")
}

func TestManifestContractReadyForYouRowPerProfile(t *testing.T) {
	kids := newTeenKidsAddon(t)
	kids.cfg.AddonToken = kidsTestToken
	kids.cfg.UsenetEnabled = true
	kids.cfg.UsenetStateDir = t.TempDir()
	kids.usenet = newUsenet(kids)
	writeReadyFile(t, kids.cfg.AltMountRoot, "/kids/rasmus.mkv")
	kids.usenet.premeasured.mu.Lock()
	kids.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt0000001": {Release: "Rasmus.Klump.2026.DANiSH.1080p", Path: "/kids/rasmus.mkv", CoveredAt: time.Now()},
	}
	kids.usenet.premeasured.mu.Unlock()

	mainRoot := t.TempDir()
	owner := newAddon(config{
		AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: mainRoot,
		UsenetEnabled: true, UsenetStateDir: t.TempDir(),
	}, nil, cinemeta{})
	writeReadyFile(t, mainRoot, "/main/matrix.mkv")
	owner.usenet.premeasured.mu.Lock()
	owner.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt0133093": {Release: "The.Matrix.1999.1080p", Path: "/main/matrix.mkv", CoveredAt: time.Now()},
	}
	owner.usenet.premeasured.mu.Unlock()

	handler, err := newProfileHandler(nil, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	for _, tc := range []struct{ name, token string }{{"main", testToken}, {"kids", kidsTestToken}} {
		manifest, _ := fetchManifest(t, server.URL+"/"+tc.token+"/manifest.json")
		validateManifestContract(t, manifest)
		ids := contractCatalogIDs(t, manifest)
		if !ids[readyForYouCatalogID] {
			t.Errorf("%s manifest missing %q: %v", tc.name, readyForYouCatalogID, ids)
			continue
		}
		found := false
		for _, raw := range contractArray(t, manifest, "", "catalogs") {
			entry, _ := raw.(map[string]any)
			if entry["id"] != readyForYouCatalogID {
				continue
			}
			if entry["name"] != readyForYouName || entry["type"] != "movie" {
				t.Errorf("%s ready row = %#v", tc.name, entry)
			}
			found = true
		}
		if !found {
			t.Errorf("%s ready row entry not found", tc.name)
		}
	}
}

func TestManifestContractContinueWatchingRowOnlyWithHistory(t *testing.T) {
	kids := newTeenKidsAddon(t)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{
		AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: t.TempDir(),
		UsenetEnabled: true, UsenetStateDir: t.TempDir(),
	}, nil, cinemeta{})
	mainTracker := newHistoryTracker()
	kidsTracker := newHistoryTracker()
	owner.playback = mainTracker
	kids.playback = kidsTracker
	handler, err := newProfileHandler(nil, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	// A profile without playback history must not list the row at all.
	fresh, _ := fetchManifest(t, server.URL+"/"+testToken+"/manifest.json")
	if contractCatalogIDs(t, fresh)[continueWatchingCatalogID] {
		t.Fatalf("fresh main profile listed %q", continueWatchingCatalogID)
	}
	freshKids, _ := fetchManifest(t, server.URL+"/"+kidsTestToken+"/manifest.json")
	if contractCatalogIDs(t, freshKids)[continueWatchingCatalogID] {
		t.Fatalf("fresh kids profile listed %q", continueWatchingCatalogID)
	}

	now := time.Now().UTC()
	mainTracker.mu.Lock()
	mainTracker.history = []PlaybackSession{
		continueSession("movie", "tt0133093", "The Matrix", "main", 500, 1000, now),
	}
	mainTracker.mu.Unlock()
	kidsTracker.mu.Lock()
	kidsTracker.history = []PlaybackSession{
		continueSession("movie", "tt0000001", "Rasmus Klump", "kids", 500, 1000, now),
	}
	kidsTracker.mu.Unlock()

	for _, tc := range []struct{ name, token, wantID string }{
		{"main", testToken, "tt0133093"},
		{"kids", kidsTestToken, "tt0000001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest, _ := fetchManifest(t, server.URL+"/"+tc.token+"/manifest.json")
			validateManifestContract(t, manifest)
			if !contractCatalogIDs(t, manifest)[continueWatchingCatalogID] {
				t.Fatalf("%s manifest missing %q", tc.name, continueWatchingCatalogID)
			}
			_, body := get(t, server.URL+"/"+tc.token+"/catalog/movie/"+continueWatchingCatalogID+".json")
			var payload struct {
				Metas []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"metas"`
			}
			if err := json.Unmarshal([]byte(body), &payload); err != nil {
				t.Fatalf("%s catalog is not JSON: %v\n%s", tc.name, err, body)
			}
			if len(payload.Metas) != 1 || payload.Metas[0].ID != tc.wantID {
				t.Fatalf("%s Fortsæt catalog = %+v, want only %s", tc.name, payload.Metas, tc.wantID)
			}
		})
	}
}

func TestManifestContractRefusesExpiredGuestPassAndUnknownTokens(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	past := time.Now().Add(-time.Hour)
	guest, err := viewers.add("Gæst", "kids", &past)
	if err != nil {
		t.Fatal(err)
	}
	rotating, err := viewers.add("Roter", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := viewers.rotate("Roter")
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Token == rotating.Token {
		t.Fatal("rotate returned the same token")
	}
	server := newTeenKidsServerWith(t, viewers)

	cases := map[string]string{
		"expired guest pass": guest.Token,
		"rotated old token":  rotating.Token,
		"unknown token":      strings.Repeat("a", 48),
	}
	for name, token := range cases {
		response, body := get(t, server.URL+"/"+token+"/manifest.json")
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404 (body %s)", name, response.StatusCode, strings.TrimSpace(body))
		}
	}
	manifest, _ := fetchManifest(t, server.URL+"/"+rotated.Token+"/manifest.json")
	validateManifestContract(t, manifest)
}

func fetchManifest(t *testing.T, url string) (map[string]any, *http.Response) {
	t.Helper()
	response, body := get(t, url)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d body %s", url, response.StatusCode, body)
	}
	var manifest map[string]any
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatalf("GET %s: manifest is not a JSON object: %v\n%s", url, err, body)
	}
	if manifest == nil {
		t.Fatalf("GET %s: manifest is null\n%s", url, body)
	}
	return manifest, response
}

func validateManifestContract(t *testing.T, manifest map[string]any) {
	t.Helper()
	contractString(t, manifest, "", "id")
	version := contractString(t, manifest, "", "version")
	if !contractSemver.MatchString(version) {
		t.Errorf("version = %q, want semantic version", version)
	}
	contractString(t, manifest, "", "name")

	types := contractStringArray(t, contractArray(t, manifest, "", "types"), "types")
	for _, want := range []string{"movie", "series"} {
		if !contractContains(types, want) {
			t.Errorf("types missing %q: %v", want, types)
		}
	}

	rawPrefixes, ok := manifest["idPrefixes"]
	if !ok {
		t.Fatal("manifest missing idPrefixes")
	}
	prefixes := contractStringArray(t, rawPrefixes, "idPrefixes")
	if !contractContains(prefixes, "tt") {
		t.Errorf("idPrefixes missing imdb prefix %q: %v", "tt", prefixes)
	}

	resources := contractArray(t, manifest, "", "resources")
	seenResources := map[string]bool{}
	for index, raw := range resources {
		switch resource := raw.(type) {
		case string:
			if strings.TrimSpace(resource) == "" {
				t.Errorf("resources[%d]: empty string", index)
				continue
			}
			seenResources[resource] = true
		case map[string]any:
			prefix := "resources[" + strconv.Itoa(index) + "]."
			name := contractString(t, resource, prefix, "name")
			seenResources[name] = true
			rawTypes, ok := resource["types"]
			if !ok {
				t.Errorf("%stypes: missing", prefix)
			} else if list := contractStringArray(t, rawTypes, prefix+"types"); len(list) == 0 {
				t.Errorf("%stypes: empty array", prefix)
			}
			if rawPrefixes, ok := resource["idPrefixes"]; ok {
				if list := contractStringArray(t, rawPrefixes, prefix+"idPrefixes"); len(list) == 0 {
					t.Errorf("%sidPrefixes: empty array", prefix)
				}
			}
		default:
			t.Errorf("resources[%d]: want string or object, got %T", index, raw)
		}
	}
	for _, want := range []string{"catalog", "stream", "meta"} {
		if !seenResources[want] {
			t.Errorf("resources missing %q: %v", want, seenResources)
		}
	}

	catalogs := contractArray(t, manifest, "", "catalogs")
	seenCatalogs := map[string]bool{}
	for index, raw := range catalogs {
		catalog, ok := raw.(map[string]any)
		if !ok {
			t.Errorf("catalogs[%d]: want object, got %T", index, raw)
			continue
		}
		prefix := "catalogs[" + strconv.Itoa(index) + "]."
		id := contractString(t, catalog, prefix, "id")
		// Nuvio catalog boards use the library display name as the catalog
		// type (e.g. "Børnefilm"), next to the standard movie/series rows.
		kind := contractString(t, catalog, prefix, "type")
		key := kind + "\x00" + id
		if seenCatalogs[key] {
			t.Errorf("%sid: duplicate catalog %q of type %q", prefix, id, kind)
		}
		seenCatalogs[key] = true
		contractString(t, catalog, prefix, "name")
		if rawExtra, ok := catalog["extra"]; ok {
			for extraIndex, rawExtraItem := range contractAnyArray(t, rawExtra, prefix+"extra") {
				extra, ok := rawExtraItem.(map[string]any)
				if !ok {
					t.Errorf("%sextra[%d]: want object, got %T", prefix, extraIndex, rawExtraItem)
					continue
				}
				extraPrefix := prefix + "extra[" + strconv.Itoa(extraIndex) + "]."
				contractString(t, extra, extraPrefix, "name")
				if rawOptions, ok := extra["options"]; ok {
					if options := contractStringArray(t, rawOptions, extraPrefix+"options"); len(options) == 0 {
						t.Errorf("%soptions: empty array", extraPrefix)
					}
				}
			}
		}
	}

	hints, ok := manifest["behaviorHints"].(map[string]any)
	if !ok {
		t.Fatal("behaviorHints missing or not an object")
	}
	for _, field := range []string{"configurable", "configurationRequired", "adult"} {
		if _, ok := hints[field].(bool); !ok {
			t.Errorf("behaviorHints.%s missing or not boolean: %#v", field, hints[field])
		}
	}
	if adult, ok := hints["adult"].(bool); ok && adult {
		t.Error("behaviorHints.adult = true; this addon does not declare adult content")
	}
}

func assertManifestOmitsCatalogs(t *testing.T, manifest map[string]any, forbidden ...string) {
	t.Helper()
	ids := contractCatalogIDs(t, manifest)
	for _, id := range forbidden {
		if ids[id] {
			t.Errorf("manifest lists adult catalog %q: %v", id, ids)
		}
	}
}

func contractCatalogIDs(t *testing.T, manifest map[string]any) map[string]bool {
	t.Helper()
	ids := map[string]bool{}
	for _, raw := range contractArray(t, manifest, "", "catalogs") {
		catalog, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := catalog["id"].(string); id != "" {
			ids[id] = true
		}
	}
	return ids
}

func contractString(t *testing.T, object map[string]any, prefix, key string) string {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("%s%s: missing", prefix, key)
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		t.Fatalf("%s%s: want non-empty string, got %#v", prefix, key, value)
	}
	return text
}

func contractArray(t *testing.T, object map[string]any, prefix, key string) []any {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("%s%s: missing", prefix, key)
	}
	return contractAnyArray(t, value, prefix+key)
}

func contractAnyArray(t *testing.T, raw any, path string) []any {
	t.Helper()
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("%s: want array, got %T", path, raw)
	}
	return list
}

func contractStringArray(t *testing.T, raw any, path string) []string {
	t.Helper()
	list := contractAnyArray(t, raw, path)
	out := make([]string, 0, len(list))
	for index, item := range list {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			t.Fatalf("%s[%d]: want non-empty string, got %#v", path, index, item)
		}
		out = append(out, text)
	}
	return out
}

func contractContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
