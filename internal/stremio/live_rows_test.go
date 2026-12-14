package stremio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadyNowCatalogListsLibraryAndPreparedTitlesWithGenreAndKidsGuard(t *testing.T) {
	mountDir := t.TempDir()
	readyFile := filepath.Join(mountDir, "movies", "Druk.2020", "Druk.mkv")
	if err := os.MkdirAll(filepath.Dir(readyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readyFile, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}

	snap := &catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"kids-film": {{ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://image.tmdb.org/t/p/w780/frost.jpg", Background: "https://image.tmdb.org/t/p/w1280/frost-bg.jpg", Genres: []string{"Animation", "Family"}}},
		},
		byID: map[string]catalogSnapshotItem{
			"tt10288566": {ID: "tt10288566", Type: "movie", Name: "Druk", Poster: "https://image.tmdb.org/t/p/w780/druk.jpg", Background: "https://image.tmdb.org/t/p/w1280/druk-bg.jpg", Genres: []string{"Drama", "Comedy"}},
			"tt2294629":  {ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://image.tmdb.org/t/p/w780/frost.jpg", Background: "https://image.tmdb.org/t/p/w1280/frost-bg.jpg", Genres: []string{"Animation", "Family"}},
		},
	}

	a := newAddon(config{AddonToken: testToken, UsenetEnabled: true, AltMountRoot: mountDir}, nil, cinemeta{})
	a.snapshot.Store(snap)
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt10288566": {Release: "Druk.2020.1080p", Path: "/movies/Druk.2020/Druk.mkv", CoveredAt: time.Now()},
		"tt2294629":  {Release: "Frost.2013.1080p", Path: "/movies/Druk.2020/Druk.mkv", CoveredAt: time.Now().Add(-time.Hour)},
	}
	a.usenet.premeasured.mu.Unlock()

	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/ready-movies.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var res struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Metas) != 2 || res.Metas[0]["id"] != "tt10288566" || res.Metas[0]["background"] != "https://image.tmdb.org/t/p/w1280/druk-bg.jpg" {
		t.Fatalf("ready-movies metas=%#v", res.Metas)
	}

	// Danish genre filter works on ready-movies.
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/ready-movies/genre=Komedie.json", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Metas) != 1 || res.Metas[0]["id"] != "tt10288566" {
		t.Fatalf("filtered ready-movies=%#v", res.Metas)
	}

	// Kids mode only shows titles present in the kids snapshot allowlist.
	a.cfg.KidsMode = true
	a.snapshot.Store(&catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"kids-film": {{ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://image.tmdb.org/t/p/w780/frost.jpg", Background: "https://image.tmdb.org/t/p/w1280/frost-bg.jpg", Genres: []string{"Animation", "Family"}}},
		},
		byID: map[string]catalogSnapshotItem{
			"tt2294629": {ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://image.tmdb.org/t/p/w780/frost.jpg", Background: "https://image.tmdb.org/t/p/w1280/frost-bg.jpg", Genres: []string{"Animation", "Family"}},
		},
	})
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/ready-movies.json", nil))
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Metas) != 1 || res.Metas[0]["id"] != "tt2294629" {
		t.Fatalf("kids ready-movies must filter adult titles: %#v", res.Metas)
	}
}

func TestFamilyPopularCatalogRanksByViewersAndPlays(t *testing.T) {
	a := newAddon(config{AddonToken: testToken}, nil, cinemeta{})
	a.playback = newPlaybackTracker("")
	a.playback.history = []PlaybackSession{
		{Profile: "main", Kind: "movie", IMDb: "tt10288566", Title: "Druk", Viewer: "Far", StartedAt: time.Now().Add(-2 * time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt10288566", Title: "Druk", Viewer: "Mor", StartedAt: time.Now().Add(-time.Hour)},
		{Profile: "main", Kind: "movie", IMDb: "tt0111161", Title: "Shawshank", Viewer: "Far", StartedAt: time.Now()},
		{Profile: "kids", Kind: "movie", IMDb: "tt2294629", Title: "Frost", Viewer: "Barn", StartedAt: time.Now()},
	}

	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/family-popular-movies.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var res struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	// Druk watched by 2 distinct viewers ranks ahead of Shawshank (1 viewer); kids profile sessions excluded.
	if len(res.Metas) != 2 || res.Metas[0]["id"] != "tt10288566" || res.Metas[1]["id"] != "tt0111161" {
		t.Fatalf("family-popular-movies=%#v", res.Metas)
	}

	// Kids profile does not expose adult family-popular catalogs.
	a.cfg.KidsMode = true
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/family-popular-movies.json", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("kids family-popular status=%d, want 404", w.Code)
	}
}

func TestSeasonalHomeMonthsGatesChristmasRows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalogs.json")
	body := `{"libraries":[{"id":"christmas","name":"Julefilm","type":"movie","rows":[
		{"id":"xmas-home","name":"Familiejulefilm","home":true,"home_months":[11,12]}
	]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	origNow := catalogNow
	t.Cleanup(func() { catalogNow = origNow })

	// December: row appears on home screen AND in its library shelf.
	catalogNow = func() time.Time { return time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC) }
	decHome := false
	for _, entry := range set.Manifest(nil) {
		if entry["id"] == "xmas-home" && entry["showInHome"] == true {
			decHome = true
		}
	}
	if !decHome {
		t.Fatal("expected Christmas row to show on home in December")
	}

	// June: row stays off home screen, while still present inside its library shelf.
	catalogNow = func() time.Time { return time.Date(2026, time.June, 15, 12, 0, 0, 0, time.UTC) }
	juneHome, juneShelf := false, false
	for _, entry := range set.Manifest(nil) {
		if entry["id"] == "xmas-home" {
			if entry["showInHome"] == true {
				juneHome = true
			}
			if entry["type"] == "Julefilm" {
				juneShelf = true
			}
		}
	}
	if juneHome || !juneShelf {
		t.Fatalf("June manifest: home=%v shelf=%v, want home=false shelf=true", juneHome, juneShelf)
	}
}

func TestReadySeriesIncludesSingleEpisodePremeasuredShowsAndExcludesFromMovies(t *testing.T) {
	mountDir := t.TempDir()
	movieFile := filepath.Join(mountDir, "movies", "Frost.2013", "Frost.mkv")
	seriesFile := filepath.Join(mountDir, "tv", "DuckTales.S01E01", "DuckTales.S01E01.mkv")
	for _, p := range []string{movieFile, seriesFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("ok"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	snap := &catalogSnapshot{
		Catalogs: map[string][]catalogSnapshotItem{
			"kids-film":   {{ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://example.test/frost.jpg"}},
			"kids-serier": {{ID: "tt0092345", Type: "series", Name: "DuckTales", Poster: "https://example.test/ducktales.jpg"}},
		},
		byID: map[string]catalogSnapshotItem{
			"tt2294629": {ID: "tt2294629", Type: "movie", Name: "Frost", Poster: "https://example.test/frost.jpg"},
			"tt0092345": {ID: "tt0092345", Type: "series", Name: "DuckTales", Poster: "https://example.test/ducktales.jpg"},
		},
	}

	a := newAddon(config{AddonToken: testToken, KidsMode: true, UsenetEnabled: true, AltMountRoot: mountDir}, nil, cinemeta{})
	a.snapshot.Store(snap)
	a.usenet.premeasured.mu.Lock()
	a.usenet.premeasured.films = map[string]premeasuredFilm{
		"tt2294629": {Release: "Frost.2013.DANiSH.1080p", Path: "/movies/Frost.2013/Frost.mkv", CoveredAt: time.Now()},
		"tt0092345": {Release: "DuckTales.S01E01.DANiSH.PDTV.x264-iMCARE", Path: "/tv/DuckTales.S01E01/DuckTales.S01E01.mkv", CoveredAt: time.Now()},
	}
	a.usenet.premeasured.mu.Unlock()

	var res struct {
		Metas []map[string]any `json:"metas"`
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/series/ready-series.json", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("ready-series status=%d body=%s", w.Code, w.Body.String())
	}
	if len(res.Metas) != 1 || res.Metas[0]["id"] != "tt0092345" {
		t.Fatalf("expected single-episode premeasured series in ready-series, got %#v", res.Metas)
	}

	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/ready-movies.json", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("ready-movies status=%d body=%s", w.Code, w.Body.String())
	}
	if len(res.Metas) != 1 || res.Metas[0]["id"] != "tt2294629" {
		t.Fatalf("expected only movie in ready-movies, got %#v", res.Metas)
	}

	// Single-episode release without snapshot entry still classifies as series.
	if got := premeasuredKind("tt9999999", premeasuredFilm{Release: "Show.S01E01.1080p"}, nil); got != "series" {
		t.Fatalf("premeasuredKind(S01E01)=%q, want series", got)
	}
	// Manifest lists both ready rows quickly via hasReadyCandidate.
	rows := a.liveManifestRows(t.Context())
	if len(rows) != 2 || rows[0]["id"] != readyMoviesCatalogID || rows[1]["id"] != readySeriesCatalogID {
		t.Fatalf("liveManifestRows=%#v", rows)
	}
}

func TestReadyRowsExcludeLibraryTitlesWithoutPlayableFiles(t *testing.T) {
	mmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/media" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{
					"id": "m-wanted", "kind": "movie", "title": "Wanted Only", "year": 2025,
					"playable_files": 0, "created_at": time.Now().UTC(),
					"identities": []map[string]any{{"namespace": "imdb", "value": "tt1111111", "state": "verified", "source": "tmdb"}},
				},
				{
					"id": "m-ready", "kind": "movie", "title": "Ready Movie", "year": 2024,
					"playable_files": 1, "created_at": time.Now().UTC(),
					"identities": []map[string]any{{"namespace": "imdb", "value": "tt2222222", "state": "verified", "source": "tmdb"}},
				},
				{
					"id": "s-wanted", "kind": "series", "title": "Wanted Series", "year": 2025,
					"playable_files": 0, "created_at": time.Now().UTC(),
					"identities": []map[string]any{{"namespace": "imdb", "value": "tt3333333", "state": "verified", "source": "tmdb"}},
				},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer mmServer.Close()

	a := newAddon(config{AddonToken: testToken, UsenetEnabled: true, AltMountRoot: t.TempDir()}, newMediaManager(mmServer.URL, "owner", mmServer.Client()), cinemeta{})
	a.snapshot.Store(&catalogSnapshot{Catalogs: map[string][]catalogSnapshotItem{}, byID: map[string]catalogSnapshotItem{}})

	// Manifest must list ready-movies (has playable_files=1) and omit ready-series (only playable_files=0).
	rows := a.liveManifestRows(t.Context())
	if len(rows) != 1 || rows[0]["id"] != readyMoviesCatalogID {
		t.Fatalf("liveManifestRows=%#v, want only ready-movies", rows)
	}

	var res struct {
		Metas []map[string]any `json:"metas"`
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/ready-movies.json", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("ready-movies status=%d body=%s", w.Code, w.Body.String())
	}
	if len(res.Metas) != 1 || res.Metas[0]["id"] != "tt2222222" {
		t.Fatalf("ready-movies must exclude library items with playable_files=0, got %#v", res.Metas)
	}

	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/series/ready-series.json", nil))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("ready-series status=%d body=%s", w.Code, w.Body.String())
	}
	if len(res.Metas) != 0 {
		t.Fatalf("ready-series must be empty when library series has playable_files=0, got %#v", res.Metas)
	}
}
