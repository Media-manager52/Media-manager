package stremio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// writeReadyFile creates a prepared file on the test AltMount mount.
func writeReadyFile(t *testing.T, root, rel string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(rel, "/")))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("ready"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadyForYouRowHidesWithoutPreparedTitles(t *testing.T) {
	root := t.TempDir()
	a := newAddon(config{AddonToken: testToken, UsenetEnabled: true, AltMountRoot: root, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	a.snapshot.Store(&catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{},
		byID:     map[string]catalogSnapshotItem{"tt0133093": {ID: "tt0133093", Type: "movie", Name: "The Matrix"}},
	})

	if rows := a.readyForYouManifestRows(t.Context()); len(rows) != 0 {
		t.Fatalf("row listed without prepared titles: %#v", rows)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/"+readyForYouCatalogID+".json", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"metas":[]`) {
		t.Fatalf("empty catalog response: %d %s", w.Code, w.Body.String())
	}

	// A recorded title whose prepared file is gone is not ready.
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt0133093": {Release: "The.Matrix.1999.1080p", Path: "/missing/matrix.mkv", CoveredAt: time.Now()},
	}
	a.usenet.premeasured.mu.Unlock()
	if rows := a.readyForYouManifestRows(t.Context()); len(rows) != 0 {
		t.Fatalf("row listed for a missing prepared file: %#v", rows)
	}
}

func TestReadyForYouRowKidsRespectsAgeLimitAndLanguage(t *testing.T) {
	mount := t.TempDir()
	writeReadyFile(t, mount, "/movies/frost.mkv")
	writeReadyFile(t, mount, "/movies/adult.mkv")
	writeReadyFile(t, mount, "/movies/english.mkv")

	snapshot := &catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"kids-film": {
				{ID: "tt2294629", Type: "movie", Name: "Frost"},
				{ID: "tt0000002", Type: "movie", Name: "English Kids"},
			},
		},
		byID: map[string]catalogSnapshotItem{
			"tt2294629": {ID: "tt2294629", Type: "movie", Name: "Frost"},
			"tt0000002": {ID: "tt0000002", Type: "movie", Name: "English Kids"},
		},
	}
	a := newAddon(config{AddonToken: testToken, KidsMode: true, UsenetEnabled: true, AltMountRoot: mount, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	a.snapshot.Store(snapshot)
	now := time.Now()
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt2294629":  {Release: "Frost.2013.DANiSH.1080p", Path: "/movies/frost.mkv", CoveredAt: now.Add(-time.Hour)},
		"tt10288566": {Release: "Druk.2020.1080p", Path: "/movies/adult.mkv", CoveredAt: now}, // newer, outside the kids snapshot
		"tt0000002":  {Release: "English.Kids.2024.1080p", Path: "/movies/english.mkv", CoveredAt: now},
	}
	a.usenet.premeasured.mu.Unlock()
	a.usenet.mu.Lock()
	a.usenet.choices["choice-en"] = choiceInfo{measured: true, title: "English.Kids.2024.1080p", audio: []string{"en"}, subtitles: []string{"da"}}
	a.usenet.mu.Unlock()

	rows := a.readyForYouManifestRows(t.Context())
	if len(rows) != 1 || rows[0]["id"] != readyForYouCatalogID || rows[0]["type"] != "movie" {
		t.Fatalf("manifest rows=%#v", rows)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/"+readyForYouCatalogID+".json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "tt2294629") {
		t.Fatalf("ready kids title missing: %s", body)
	}
	if strings.Contains(body, "tt10288566") || strings.Contains(body, "tt0000002") {
		t.Fatalf("row returned a title outside the age or language preference: %s", body)
	}
}

func TestReadyForYouRowOrdersNewestFirstCapsAndCaches(t *testing.T) {
	mount := t.TempDir()
	snapshot := &catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{}, byID: map[string]catalogSnapshotItem{}}
	films := map[string]premeasuredFilm{}
	base := time.Now().Add(-time.Hour)
	for i := range readyForYouLimit + 3 {
		imdb := fmt.Sprintf("tt%07d", i+1)
		rel := fmt.Sprintf("/movies/%d.mkv", i)
		writeReadyFile(t, mount, rel)
		films[imdb] = premeasuredFilm{Release: fmt.Sprintf("Film.%d.1080p", i), Path: rel, CoveredAt: base.Add(time.Duration(i) * time.Minute)}
		snapshot.byID[imdb] = catalogSnapshotItem{ID: imdb, Type: "movie", Name: fmt.Sprintf("Film %d", i)}
	}
	a := newAddon(config{AddonToken: testToken, UsenetEnabled: true, AltMountRoot: mount, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	a.snapshot.Store(snapshot)
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = films
	a.usenet.premeasured.mu.Unlock()

	w := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/"+readyForYouCatalogID+".json", nil)
	a.routes().ServeHTTP(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if etag := w.Header().Get("ETag"); etag == "" {
		t.Fatal("catalog answer missing ETag")
	}
	if cache := w.Header().Get("Cache-Control"); !strings.Contains(cache, "max-age=") {
		t.Fatalf("Cache-Control=%q", cache)
	}
	var res struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Metas) != readyForYouLimit {
		t.Fatalf("capped row has %d items, want %d", len(res.Metas), readyForYouLimit)
	}
	// Newest evidence (highest i) comes first.
	newest := fmt.Sprintf("tt%07d", readyForYouLimit+3)
	if res.Metas[0]["id"] != newest {
		t.Fatalf("first item=%v, want newest %s", res.Metas[0]["id"], newest)
	}

	// Conditional request answers with 304 like the other catalogs.
	conditional := httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/"+readyForYouCatalogID+".json", nil)
	conditional.Header.Set("If-None-Match", w.Header().Get("ETag"))
	w304 := httptest.NewRecorder()
	a.routes().ServeHTTP(w304, conditional)
	if w304.Code != http.StatusNotModified {
		t.Fatalf("conditional status=%d, want 304", w304.Code)
	}
}

func TestReadyForYouRowPerformsNoSearchCalls(t *testing.T) {
	mount := t.TempDir()
	writeReadyFile(t, mount, "/matrix.mkv")
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "no network expected", http.StatusInternalServerError)
	}))
	defer upstream.Close()

	cfg := config{
		AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", UsenetEnabled: true,
		AltMountRoot: mount, UsenetStateDir: t.TempDir(), MMBaseURL: upstream.URL, MMOwnerToken: "owner",
		TMDBBaseURL: upstream.URL, CinemetaURL: upstream.URL,
	}
	a := newAddon(cfg, newMediaManager(upstream.URL, "owner", upstream.Client()), cinemeta{base: upstream.URL, client: upstream.Client()})
	a.snapshot.Store(&catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{}, byID: map[string]catalogSnapshotItem{"tt0133093": {ID: "tt0133093", Type: "movie", Name: "The Matrix"}},
	})
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt0133093": {Release: "The.Matrix.1999.1080p", Path: "/matrix.mkv", CoveredAt: time.Now()},
	}
	a.usenet.premeasured.mu.Unlock()

	if rows := a.readyForYouManifestRows(t.Context()); len(rows) == 0 {
		t.Fatal("ready row was not built")
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/"+readyForYouCatalogID+".json", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "tt0133093") {
		t.Fatalf("catalog answer: %d %s", w.Code, w.Body.String())
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("building the row made %d upstream requests, want 0", got)
	}
}
