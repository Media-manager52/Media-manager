package stremio

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const testToken = "0123456789abcdef0123456789abcdef-test"

type fakeMM struct {
	mu          sync.Mutex
	media       []map[string]any
	details     map[string]map[string]any
	files       map[string]map[string]any
	discovery   map[string]map[string]any
	created     []map[string]any
	workflows   map[string][]map[string]any
	mediaReads  int
	detailReads int
}

func (f *fakeMM) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer owner-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		reply := func(status int, data any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && path == "/api/v1/media":
			f.mediaReads++
			if r.URL.Query().Get("offset") != "0" {
				reply(200, []any{})
				return
			}
			reply(200, f.media)
		case r.Method == http.MethodPost && path == "/api/v1/media":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.created = append(f.created, body)
			reply(201, map[string]any{})
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/media/") && strings.HasSuffix(path, "/detail"):
			f.detailReads++
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/media/"), "/detail")
			if detail, ok := f.details[id]; ok {
				reply(200, detail)
				return
			}
			reply(404, nil)
		case r.Method == http.MethodPost && strings.HasPrefix(path, "/api/v1/media/") && strings.HasSuffix(path, "/workflows"):
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/media/"), "/workflows")
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if f.workflows == nil {
				f.workflows = map[string][]map[string]any{}
			}
			f.workflows[id] = append(f.workflows[id], body)
			reply(201, map[string]any{})
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/files/"):
			if file, ok := f.files[strings.TrimPrefix(path, "/api/v1/files/")]; ok {
				reply(200, file)
				return
			}
			reply(404, nil)
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/discovery/"):
			key := strings.TrimPrefix(path, "/api/v1/discovery/")
			if season := r.URL.Query().Get("season"); season != "" {
				key += "?season=" + season
			}
			if detail, ok := f.discovery[key]; ok {
				reply(200, detail)
				return
			}
			reply(404, nil)
		case r.Method == http.MethodGet && path == "/api/v1/streaming/health":
			reply(200, map[string]string{"status": "healthy"})
		default:
			t.Errorf("unexpected Media Manager call %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func newTestAddon(t *testing.T, mm *fakeMM, root string) (*httptest.Server, *addon) {
	t.Helper()
	mmServer := httptest.NewServer(mm.handler(t))
	t.Cleanup(mmServer.Close)
	cinemetaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/movie/tt0133093.json":
			_, _ = io.WriteString(w, `{"meta":{"name":"The Matrix","year":"1999","moviedb_id":603}}`)
		case "/meta/movie/tt0000666.json":
			_, _ = io.WriteString(w, `{"meta":{"name":"Wrong Mapping","year":"2001","moviedb_id":999}}`)
		case "/meta/series/tt0388595.json":
			_, _ = io.WriteString(w, `{"meta":{"name":"Extreme Makeover: Home Edition","year":"2003–2020","moviedb_id":721,"poster":"https://images.example.test/emhe.jpg"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cinemetaServer.Close)
	cfg := config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", AltMountRoot: root}
	a := newAddon(cfg, newMediaManager(mmServer.URL, "owner-token", mmServer.Client()), cinemeta{base: cinemetaServer.URL, client: cinemetaServer.Client()})
	server := httptest.NewServer(a.routes())
	t.Cleanup(server.Close)
	return server, a
}

func fixture(t *testing.T) (*fakeMM, string) {
	t.Helper()
	root := t.TempDir()
	movieDir := filepath.Join(root, "media-manager", "matrix")
	if err := os.MkdirAll(movieDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(movieDir, "The.Matrix.1999.mkv"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	matrixFile := map[string]any{"id": "file-matrix", "media_id": "m-matrix", "media_kind": "movie", "state": "current", "origin": "altmount", "variant": "default", "source_relative": "media-manager/matrix/The.Matrix.1999.mkv", "destination_relative": "The Matrix (1999)/The Matrix (1999) [1080p].mkv", "source_size_bytes": 10, "quality_evidence": map[string]any{"facts": map[string]any{"resolution": "1080p", "video_codec": "h264", "audio_codecs": []string{"ac3"}, "audio_languages": []string{"en"}, "subtitle_languages": []string{"da"}}}}
	episodeFile := map[string]any{"id": "file-emhe", "media_id": "m-emhe", "media_kind": "series", "state": "current", "origin": "altmount", "variant": "season:05:episode:13", "source_relative": "media-manager/matrix/The.Matrix.1999.mkv", "destination_relative": "EMHE/Season 05/EMHE - S05E13.mkv"}
	mm := &fakeMM{
		media: []map[string]any{
			{"id": "m-matrix", "kind": "movie", "title": "The Matrix", "year": 1999, "created_at": "2026-01-01T00:00:00Z", "identities": []map[string]any{{"namespace": "imdb", "value": "tt0133093", "state": "verified"}}},
			{"id": "m-emhe", "kind": "series", "title": "Extreme Makeover: Home Edition", "year": 2003, "created_at": "2026-02-01T00:00:00Z", "identities": []map[string]any{{"namespace": "imdb", "value": "tt0388595", "state": "verified"}, {"namespace": "tmdb", "value": "721", "state": "verified"}}},
			{"id": "m-noimdb", "kind": "movie", "title": "No IMDb", "year": 2000, "identities": []map[string]any{{"namespace": "tmdb", "value": "1", "state": "verified"}}},
		},
		details: map[string]map[string]any{
			"m-matrix": {"media": map[string]any{"id": "m-matrix"}, "files": []any{matrixFile}, "workflows": []any{map[string]any{"variant": "default", "state": "plex_confirmed", "terminal_at": "2026-01-02T00:00:00Z"}}},
			"m-emhe": {"media": map[string]any{"id": "m-emhe"}, "files": []any{episodeFile}, "seasons": []any{
				map[string]any{"number": 5, "state": "complete", "workflow_state": "plex_confirmed"},
				map[string]any{"number": 1, "state": "wanted", "workflow_state": "waiting", "waiting_reason": "No season pack observed."},
			}},
		},
		files: map[string]map[string]any{"file-matrix": matrixFile, "file-gone": {"id": "file-gone", "state": "replaced", "origin": "altmount", "source_relative": "media-manager/matrix/The.Matrix.1999.mkv"}},
		discovery: map[string]map[string]any{
			"tv/721?season=6": {"kind": "series", "title": "Extreme Makeover: Home Edition", "tmdb_id": 721, "season": map[string]any{"number": 6, "episodes": []any{map[string]any{"number": 1, "provider_id": "e1", "title": "One", "air_date": "2008-09-28"}}}},
			"movie/999":       {"kind": "movie", "title": "Something Else", "year": 2001, "tmdb_id": 999, "identities": []any{map[string]any{"namespace": "tmdb", "value": "999", "source": "seerr_metadata"}, map[string]any{"namespace": "imdb", "value": "tt7777777", "source": "seerr_metadata"}}},
		},
	}
	// The real detail endpoint includes the full media item and identities.
	mm.details["m-matrix"]["media"] = mm.media[0]
	mm.details["m-emhe"]["media"] = mm.media[1]
	return mm, root
}

func get(t *testing.T, url string, headers ...string) (*http.Response, string) {
	t.Helper()
	request, _ := http.NewRequest(http.MethodGet, url, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response, string(body)
}

func TestTokenGatesEveryRoute(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	if response, _ := get(t, server.URL+"/wrong-token-wrong-token-wrong-token/manifest.json"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong token: got %d", response.StatusCode)
	}
	response, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	if response.StatusCode != http.StatusOK || response.Header.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(body, `"mm-movies"`) {
		t.Fatalf("manifest: %d %s", response.StatusCode, body)
	}
}

func TestCatalogListsIMDbItemsAndSearches(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	_, body := get(t, server.URL+"/"+testToken+"/catalog/movie/mm-movies.json")
	if !strings.Contains(body, "tt0133093") || strings.Contains(body, "No IMDb") || strings.Contains(body, "tt0388595") {
		t.Fatalf("movie catalog: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/catalog/series/mm-series/search=makeover.json")
	if !strings.Contains(body, "tt0388595") {
		t.Fatalf("series search: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/catalog/series/mm-series/search=matrix.json")
	if !strings.Contains(body, `"metas":[]`) {
		t.Fatalf("series search should be empty: %s", body)
	}
}

func TestStreamsForLibraryMovieAndEpisode(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	_, body := get(t, server.URL+"/"+testToken+"/stream/movie/tt0133093.json")
	if !strings.Contains(body, "https://stremio.example.test/"+testToken+"/play/file-matrix/") || !strings.Contains(body, `"notWebReady":true`) {
		t.Fatalf("movie stream: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:5:13.json")
	if !strings.Contains(body, "/play/file-emhe/") {
		t.Fatalf("episode stream: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:1:2.json")
	if !strings.Contains(body, "Season 1: Waiting for a release") || !strings.Contains(body, "externalUrl") {
		t.Fatalf("waiting season should show status: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:6:1.json")
	if !strings.Contains(body, "Request season 6") || !strings.Contains(body, "/request/series/tt0388595:6:1") {
		t.Fatalf("missing season should offer a request: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/movie/tt9999999.json")
	if !strings.Contains(body, "Request this movie") {
		t.Fatalf("unknown movie should offer a request: %s", body)
	}
}

func TestStreamsAreCachedAcrossRepeatedOpens(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	path := server.URL + "/" + testToken + "/stream/movie/tt0133093.json"
	_, first := get(t, path)
	mm.mu.Lock()
	mediaReads, detailReads := mm.mediaReads, mm.detailReads
	mm.mu.Unlock()
	_, second := get(t, path)
	if first != second {
		t.Fatal("cached stream response changed")
	}
	mm.mu.Lock()
	defer mm.mu.Unlock()
	if mm.mediaReads != mediaReads || mm.detailReads != detailReads {
		t.Fatalf("repeated open hit upstreams: media %d->%d detail %d->%d", mediaReads, mm.mediaReads, detailReads, mm.detailReads)
	}
}

func TestPlayServesRangesOnlyForCurrentFiles(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	response, body := get(t, server.URL+"/"+testToken+"/play/file-matrix/x.mkv", "Range", "bytes=2-5")
	if response.StatusCode != http.StatusPartialContent || body != "2345" || response.Header.Get("Content-Type") != "video/x-matroska" {
		t.Fatalf("range: %d %q %s", response.StatusCode, body, response.Header.Get("Content-Type"))
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/play/file-gone/x.mkv"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("replaced file must not play: %d", response.StatusCode)
	}
}

func TestContainedPathRefusesEscapes(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"../secret", "a/../../secret", "/etc/passwd", "link/secret", ""} {
		if _, err := containedPath(root, relative); err == nil {
			t.Errorf("%q should be refused", relative)
		}
	}
}

func TestRequestPageNeverCreatesAndPostCreatesSeason(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	pageURL := server.URL + "/" + testToken + "/request/series/tt0388595:6:1"
	response, body := get(t, pageURL)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Request season 6") || response.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("page: %d %s", response.StatusCode, body)
	}
	if len(mm.workflows) != 0 || len(mm.created) != 0 {
		t.Fatal("GET must not create anything")
	}
	post, err := http.Post(pageURL, "application/x-www-form-urlencoded", nil)
	if err != nil {
		t.Fatal(err)
	}
	postBody, _ := io.ReadAll(post.Body)
	post.Body.Close()
	if !strings.Contains(string(postBody), "Requested season 6") {
		t.Fatalf("post: %s", postBody)
	}
	calls := mm.workflows["m-emhe"]
	if len(calls) != 1 {
		t.Fatalf("expected one season workflow, got %v", calls)
	}
	season := calls[0]["season"].(map[string]any)
	if season["number"].(float64) != 6 || len(season["episodes"].([]any)) != 1 || season["prefer_season_pack"] != true {
		t.Fatalf("season body: %v", season)
	}
}

func TestRequestCreatesMovieWithMatchingIdentity(t *testing.T) {
	mm, root := fixture(t)
	mm.media = mm.media[1:] // The Matrix is not in the library yet
	mm.discovery["movie/603"] = map[string]any{"kind": "movie", "title": "The Matrix", "year": 1999, "tmdb_id": 603, "metadata": map[string]any{"overview": "Neo."}, "identities": []any{map[string]any{"namespace": "tmdb", "value": "603", "source": "seerr_metadata"}, map[string]any{"namespace": "imdb", "value": "tt0133093", "source": "seerr_metadata"}}}
	_, a := newTestAddon(t, mm, root)
	message, err := a.request(t.Context(), target{Kind: "movie", IMDb: "tt0133093"})
	if err != nil || !strings.Contains(message, "Requested") {
		t.Fatalf("request: %q %v", message, err)
	}
	if len(mm.created) != 1 {
		t.Fatalf("expected one create, got %d", len(mm.created))
	}
	body := mm.created[0]
	encoded, _ := json.Marshal(body)
	for _, want := range []string{`"kind":"movie"`, `"year":1999`, `"search_immediately":true`, `"state":"verified"`, `"value":"tt0133093"`, `"overview":"Neo."`} {
		if !strings.Contains(string(encoded), want) {
			t.Errorf("create body missing %s: %s", want, encoded)
		}
	}
}

func TestRequestRefusesMismatchedIMDb(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	if _, err := a.request(t.Context(), target{Kind: "movie", IMDb: "tt0000666"}); err == nil || !strings.Contains(err.Error(), "belongs to tt7777777") {
		t.Fatalf("expected mismatch refusal, got %v", err)
	}
	if len(mm.created) != 0 {
		t.Fatal("nothing may be created on an identity mismatch")
	}
}

func TestRequestDoesNothingForAvailableMovie(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	message, err := a.request(t.Context(), target{Kind: "movie", IMDb: "tt0133093"})
	if err != nil || !strings.Contains(message, "already has this") || len(mm.created)+len(mm.workflows) != 0 {
		t.Fatalf("got %q %v", message, err)
	}
}

func TestSeasonPackFilesMatchByPublishedEpisodeName(t *testing.T) {
	pack := func(name string) managedFile {
		return managedFile{Variant: "season:01", DestinationRelative: "East of Eden (2026) {tvdb-430034}/Season 01/" + name}
	}
	cases := []struct {
		file    managedFile
		episode int
		want    bool
	}{
		{pack("East of Eden (2026) - S01E03 - In the Valley [2160p MM-01 eac3_atmos webdl].mkv"), 3, true},
		{pack("East of Eden (2026) - S01E03 - In the Valley [2160p MM-01 eac3_atmos webdl].mkv"), 4, false},
		{pack("East of Eden (2026) - S01E01-E02 [1080p].mkv"), 2, true},
		{pack("East of Eden (2026) - S01E01-E02 [1080p].mkv"), 3, false},
		{pack("East of Eden (2026) - S01E05.mkv"), 5, true},
		{pack("Mystery Show S01E09 (2026) - S01E04 - Title.mkv"), 9, false},
		{managedFile{Variant: "season:02", DestinationRelative: "X (2026) - S01E03 - T.mkv"}, 3, false},
		{managedFile{Variant: "season:01", DestinationRelative: "X (2026) - S02E03 - T.mkv"}, 3, false},
		{managedFile{Variant: "season:01:episode:03", DestinationRelative: "anything.mkv"}, 3, true},
	}
	for _, tc := range cases {
		if got := coversEpisode(tc.file, target{Kind: "series", IMDb: "tt21097264", Season: 1, Episode: tc.episode}); got != tc.want {
			t.Errorf("%s variant %s episode %d: got %v", tc.file.DestinationRelative, tc.file.Variant, tc.episode, got)
		}
	}
}

func TestSeasonPackStreamsThroughHTTP(t *testing.T) {
	mm, root := fixture(t)
	detail := mm.details["m-emhe"]
	detail["files"] = append(detail["files"].([]any), map[string]any{"id": "file-pack-e2", "state": "current", "origin": "altmount", "variant": "season:01", "source_relative": "media-manager/matrix/The.Matrix.1999.mkv", "destination_relative": "EMHE (2003) {tvdb-73444}/Season 01/Extreme Makeover- Home Edition (2003) - S01E02 - Two [1080p].mkv"})
	detail["seasons"] = []any{map[string]any{"number": 1, "state": "wanted", "workflow_state": "plex_confirmed"}}
	server, _ := newTestAddon(t, mm, root)
	_, body := get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:1:2.json")
	if !strings.Contains(body, "/play/file-pack-e2/") {
		t.Fatalf("pack episode should stream: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt0388595:1:9.json")
	if !strings.Contains(body, "has no file for episode 9") {
		t.Fatalf("missing pack episode should say so: %s", body)
	}
}

// Nuvio refuses to play a title whose id no addon declares ("Playback isn't
// available for this title with your current setup"); titles from its TMDB
// rows, search, Trakt and Simkl use tmdb: ids.
func TestStreamsAcceptTMDBIds(t *testing.T) {
	mm, root := fixture(t)
	server, a := newTestAddon(t, mm, root)
	var lookups atomic.Int32
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups.Add(1)
		switch r.URL.Path {
		case "/movie/603":
			_, _ = io.WriteString(w, `{"id":603,"title":"The Matrix","release_date":"1999-03-30","imdb_id":"tt0133093","external_ids":{"imdb_id":"tt0133093"}}`)
		case "/tv/721":
			_, _ = io.WriteString(w, `{"id":721,"name":"Extreme Makeover: Home Edition","first_air_date":"2003-12-03","external_ids":{"imdb_id":"tt0388595"}}`)
		case "/movie/1":
			_, _ = io.WriteString(w, `{"id":1,"title":"No IMDb","release_date":"2026-01-01","imdb_id":null,"external_ids":{"imdb_id":null}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tmdb.Close)
	a.tmdb = newTMDBResolver(tmdb.URL, "token")

	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	if !strings.Contains(body, `"idPrefixes":["tt","tmdb:"]`) {
		t.Fatalf("manifest does not declare tmdb: stream ids: %s", body)
	}
	_, viaIMDb := get(t, server.URL+"/"+testToken+"/stream/movie/tt0133093.json")
	_, viaTMDB := get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:603.json")
	if viaTMDB != viaIMDb || !strings.Contains(viaTMDB, "/play/file-matrix/") {
		t.Fatalf("tmdb movie stream differs from imdb stream:\n%s\n%s", viaTMDB, viaIMDb)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tmdb:721:5:13.json")
	if !strings.Contains(body, "/play/file-emhe/") {
		t.Fatalf("tmdb episode stream: %s", body)
	}
	// Without Usenet configured a TMDB-only title has nothing to offer, and
	// must not offer an IMDb-keyed request page either.
	_, body = get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:1.json")
	if strings.TrimSpace(body) != `{"streams":[]}` {
		t.Fatalf("title without IMDb link: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:404.json")
	if strings.TrimSpace(body) != `{"streams":[]}` {
		t.Fatalf("unknown TMDB title: %s", body)
	}
	before := lookups.Load()
	get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:603.json")
	get(t, server.URL+"/"+testToken+"/stream/movie/tmdb:1.json")
	if lookups.Load() != before {
		t.Fatal("TMDB id mapping was not cached")
	}
	for _, bad := range []string{"tmdb:abc", "tmdb:603:1", "tmdb:-5", "tmdb:0"} {
		_, body = get(t, server.URL+"/"+testToken+"/stream/movie/"+bad+".json")
		if !strings.Contains(body, `"streams":[]`) {
			t.Fatalf("malformed id %s: %s", bad, body)
		}
	}
}

func TestParseStreamTargetKeepsTMDBOnlyIDs(t *testing.T) {
	movie, ok := parseStreamTarget("movie", "tmdb:241554.json")
	if id, tmdb := movie.tmdbID(); !ok || !tmdb || id != 241554 || movie.stremioID() != "tmdb:241554" {
		t.Fatalf("movie=%+v ok=%v", movie, ok)
	}
	episode, ok := parseStreamTarget("series", "tmdb:241554:1:3")
	if !ok || episode.Season != 1 || episode.Episode != 3 || episode.stremioID() != "tmdb:241554:1:3" {
		t.Fatalf("episode=%+v ok=%v", episode, ok)
	}
	for _, bad := range []string{"tmdb:241554:1", "tmdb:x:1:2", "tmdb:241554:0:0"} {
		if _, ok := parseStreamTarget("series", bad); ok {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, ok := parseTarget("movie", "tmdb:241554"); ok {
		t.Fatal("request pages must stay IMDb-only")
	}
}

func TestRequestAnswersJSONWhenAsked(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	pageURL := server.URL + "/" + testToken + "/request/series/tt0388595:6:1"
	ask := func(method string) map[string]any {
		t.Helper()
		request, _ := http.NewRequest(method, pageURL, nil)
		request.Header.Set("Accept", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s headers: %v", method, response.Header)
		}
		var out map[string]any
		if err := json.NewDecoder(response.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	status := ask("GET")
	if status["canRequest"] != true || status["subject"] != "season 6" || status["available"] != false || status["poster"] != "https://images.example.test/emhe.jpg" || len(mm.workflows) != 0 {
		t.Fatalf("status: %v (workflows %v)", status, mm.workflows)
	}
	result := ask("POST")
	if result["canRequest"] != false || result["submitted"] != true || !strings.Contains(result["message"].(string), "Requested season 6") || len(mm.workflows["m-emhe"]) != 1 {
		t.Fatalf("result: %v", result)
	}
}
