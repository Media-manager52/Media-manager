package stremio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestSnapshotCatalogServesMetas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	items := []catalogSnapshotItem{
		{ID: "tt0111161", Type: "movie", Name: "The Shawshank Redemption", Poster: "https://example.test/p.jpg", Background: "https://image.tmdb.org/t/p/w1280/bg.jpg", ReleaseInfo: "1994", Genres: []string{"Crime", "Drama"}},
		{ID: "tt0068646", Type: "movie", Name: "The Godfather", ReleaseInfo: "1972"},
	}
	raw, err := json.Marshal(map[string]any{"source": "test", "catalogs": map[string][]catalogSnapshotItem{"test": items}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadCatalogSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	a := &addon{}
	a.snapshot.Store(snapshot)

	request := httptest.NewRequest("GET", "/catalog/movie/test.json", nil)
	response := httptest.NewRecorder()
	a.snapshotCatalog(response, request, []string{"test"}, "movie", "", false)
	if response.Code != 200 {
		t.Fatalf("status = %d", response.Code)
	}
	var body struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Metas) != 2 || body.Metas[0]["id"] != "tt0111161" {
		t.Fatalf("metas = %#v", body.Metas)
	}
	if body.Metas[0]["background"] != "https://image.tmdb.org/t/p/w1280/bg.jpg" {
		t.Fatalf("expected catalog background, got %#v", body.Metas[0])
	}
	if _, has := body.Metas[1]["background"]; has {
		t.Fatalf("empty background should be omitted: %#v", body.Metas[1])
	}
	if genres, _ := body.Metas[0]["genres"].([]any); len(genres) != 2 || genres[0] != "Krimi" || genres[1] != "Drama" {
		t.Fatalf("expected Danish catalog genres [Krimi Drama], got %#v", body.Metas[0]["genres"])
	}

	response = httptest.NewRecorder()
	a.snapshotCatalog(response, request, []string{"test"}, "movie", "search=godfather", false)
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Metas) != 1 || body.Metas[0]["id"] != "tt0068646" {
		t.Fatalf("search metas = %#v", body.Metas)
	}

	response = httptest.NewRecorder()
	a.snapshotCatalog(response, request, []string{"test"}, "movie", "skip=1", false)
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Metas) != 1 || body.Metas[0]["id"] != "tt0068646" {
		t.Fatalf("skip metas = %#v", body.Metas)
	}

	response = httptest.NewRecorder()
	a.snapshotCatalog(response, request, []string{"test"}, "movie", "search=the&skip=1", false)
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Metas) != 1 || body.Metas[0]["id"] != "tt0068646" {
		t.Fatalf("search+skip metas = %#v", body.Metas)
	}
}

func TestSnapshotMetaRejectsUnknownYear(t *testing.T) {
	a := &addon{}
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{
		"tt13152476": {ID: "tt13152476", Type: "movie", Name: "Untitled James Bond Film"},
	}})
	if _, _, ok := a.snapshotMeta("movie", "tt13152476"); ok {
		t.Fatal("snapshot metadata without a year must fall through to TMDB/Cinemeta")
	}
}

func TestKidsCatalogReloadIsAtomicAndKeepsLastGoodSnapshot(t *testing.T) {
	_, _, a := newKidsAddonWithService(t)
	original, err := os.ReadFile(a.cfg.CatalogSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 200 {
				a.kidsAllowed(target{Kind: "movie", IMDb: "tt0000001"})
				a.currentSnapshot().Has("kids-movies-popular")
			}
		})
	}
	for range 4 {
		if err := os.WriteFile(a.cfg.CatalogSnapshot, original, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := a.reloadSnapshot(); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
	lastGood := a.currentSnapshot()
	if err := os.WriteFile(a.cfg.CatalogSnapshot, []byte(`{"catalogs":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadSnapshot(); err == nil || a.currentSnapshot() != lastGood {
		t.Fatal("invalid refresh replaced the allowlist")
	}
	updated := strings.ReplaceAll(string(original), "tt0000001", "tt0000002")
	if err := os.WriteFile(a.cfg.CatalogSnapshot, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.reloadSnapshot(); err != nil {
		t.Fatal(err)
	}
	if a.kidsAllowed(target{Kind: "movie", IMDb: "tt0000001"}) || !a.kidsAllowed(target{Kind: "movie", IMDb: "tt0000002"}) {
		t.Fatal("playback allowlist did not follow refresh")
	}
}

func TestMainCatalogReloadsToo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog-snapshot.json")
	write := func(id string) {
		t.Helper()
		body := `{"source":"test","catalogs":{"english-movies-top":[{"id":"` + id + `","type":"movie","name":"Film","releaseInfo":"2020"}]}}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("tt0000001")
	a := &addon{cfg: config{CatalogSnapshot: path}}
	if err := a.reloadSnapshot(); err != nil {
		t.Fatal(err)
	}
	write("tt0000002")
	if err := a.reloadSnapshot(); err != nil {
		t.Fatal(err)
	}
	if items := a.currentSnapshot().Catalogs["english-movies-top"]; len(items) != 1 || items[0].ID != "tt0000002" {
		t.Fatalf("main snapshot did not follow the refresh: %#v", items)
	}
}
