package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTitleRowWarmsOnlyFirstCardsAndSharesFetch(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		_, _ = io.WriteString(w, `{"meta":{"name":"Kysten","description":"En dansk film"}}`)
	}))
	defer provider.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := newAddon(config{AddonToken: testToken}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	snapshot, err := parseCatalogSnapshot([]byte(`{"catalogs":{"popular":[{"id":"tt0000001","name":"Kysten"},{"id":"tt0000002"},{"id":"tt0000003"},{"id":"tt0000004"}]}}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	a.snapshot.Store(snapshot)
	q := &titleQueue{jobs: make(chan titleRequest, 4), budget: prewarmBudget{limit: 1}}
	a.titleQueue = q
	handler := a.routes()
	for _, extra := range []string{"/search=Kysten", "/skip=1", "/genre=Drama", "", ""} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/catalog/movie/popular"+extra+".json", nil))
		if w.Code != 200 || extra != "" && len(q.jobs) != 0 {
			t.Fatalf("extra=%q status=%d queued=%d", extra, w.Code, len(q.jobs))
		}
	}
	if len(q.jobs) != 3 || calls.Load() != 0 {
		t.Fatalf("queued=%d calls=%d", len(q.jobs), calls.Load())
	}
	go q.run(ctx)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker never started")
	}
	waiter, stop := context.WithCancel(ctx)
	stop()
	if _, err := a.contentMeta(waiter, "movie", "tt0000001"); err != context.Canceled {
		t.Fatalf("cancelled waiter: %v", err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/movie/tt0000001.json", nil))
		done <- w
	}()
	close(release)
	w := <-done
	if w.Code != 200 || !strings.Contains(w.Body.String(), "En dansk film") || calls.Load() != 1 {
		t.Fatalf("page %s, calls %d", w.Body, calls.Load())
	}
	if q.warm(ctx, titleRequest{a, "movie", "tt0000002"}) {
		t.Fatal("background budget exceeded")
	}
}

func TestTitleRefreshRetainsFreshPageOnFailure(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"meta":{"name":"New"}}`)
	}))
	defer provider.Close()
	a := newAddon(config{}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	q := &titleQueue{jobs: make(chan titleRequest, 1), budget: prewarmBudget{limit: 2}}
	a.titleQueue = q
	const key = "movie:tt1234567"
	a.metaCache.entries = map[string]titleEntry{key: {[]byte("original"), time.Now().Add(time.Minute), true}}
	a.metaCache.bytes = len("original")
	got, err := a.contentMeta(t.Context(), "movie", "tt1234567")
	if err != nil || string(got) != "original" || len(q.jobs) != 1 {
		t.Fatalf("page=%s, err=%v jobs=%d", got, err, len(q.jobs))
	}
	job := <-q.jobs
	q.warm(t.Context(), job)
	if b, ok := a.metaCache.get(key); !ok || string(b) != "original" {
		t.Fatal("failed refresh replaced usable page")
	}
	fail.Store(false)
	q.warm(t.Context(), job)
	if b, ok := a.metaCache.get(key); !ok || !bytes.Contains(b, []byte("New")) {
		t.Fatal("successful refresh did not replace old page")
	}
}

func TestTitleCheckpointPreservesExpiryAndProfileBoundaries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "title-pages-kids.json")
	cfg := config{KidsMode: true, AddonToken: testToken}
	snapshot, err := parseCatalogSnapshot([]byte(`{"catalogs":{"row":[{"type":"series","id":"tt30579835"}]}}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	a := newAddon(cfg, nil, cinemeta{})
	a.snapshot.Store(snapshot)
	const key = "series:tt30579835"
	a.metaCache.put(key, []byte(hindsgavlCinemeta), metaCacheTTL)
	a.metaCache.put("movie:tt1234567", []byte(`{"meta":{"type":"movie","id":"tt1234567","name":"Fallback"}}`), metaErrorCacheTTL)
	a.saveTitlePages(path)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("checkpoint: %v %v", fi, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("Fallback")) || bytes.Contains(raw, []byte(testToken)) {
		t.Fatalf("unexpected checkpoint %v", err)
	}
	b := newAddon(cfg, nil, cinemeta{})
	b.snapshot.Store(snapshot)
	b.restoreTitlePages(path)
	if !b.metaCache.entries[key].until.Equal(a.metaCache.entries[key].until) {
		t.Fatal("expiry changed")
	}
	got, err := b.contentMeta(t.Context(), "series", "tt30579835")
	if err != nil || !bytes.Contains(got, []byte("Jul på Hindsgavl")) {
		t.Fatalf("offline restart: %s %v", got, err)
	}
	b.snapshot.Store(nil)
	w := httptest.NewRecorder()
	b.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/series/tt30579835.json", nil))
	if w.Code != 404 {
		t.Fatalf("removed title served to kids: %d", w.Code)
	}
	adult := newAddon(config{}, nil, cinemeta{})
	adult.restoreTitlePages(path)
	if _, ok := adult.metaCache.get(key); ok {
		t.Fatal("crossed profile boundary")
	}
	var disk titleStore
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	disk.Pages[0].Until = time.Now().Add(-time.Minute)
	expired, _ := json.Marshal(disk)
	for _, bad := range [][]byte{expired, []byte("{")} {
		if err := os.WriteFile(path, bad, 0600); err != nil {
			t.Fatal(err)
		}
		restored := newAddon(cfg, nil, cinemeta{})
		restored.snapshot.Store(snapshot)
		restored.restoreTitlePages(path)
		if _, ok := restored.metaCache.get(key); ok {
			t.Fatal("used expired or malformed page")
		}
	}
}

func TestTitleCacheEvictsOneAtCapacity(t *testing.T) {
	c := &titleCache{}
	c.put("first", []byte("old"), metaErrorCacheTTL)
	for i := range maxTitlePages {
		c.put(fmt.Sprint(i), []byte("new"), metaCacheTTL)
	}
	if len(c.entries) != maxTitlePages || c.bytes != 3*maxTitlePages {
		t.Fatal("cache flushed at capacity")
	}
	if _, ok := c.get("first"); ok {
		t.Fatal("earliest expiry retained")
	}
}

func TestTitleSeasonOverlapKeepsTVDBAdditions(t *testing.T) {
	first := make(chan struct{})
	var firstCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt30579835.json":
			_, _ = io.WriteString(w, hindsgavlCinemeta)
		case "/login":
			_, _ = io.WriteString(w, `{"data":{"token":"tok"}}`)
		case "/search/remoteid/tt30579835":
			_, _ = io.WriteString(w, `{"data":[{"series":{"id":443062}}]}`)
		case "/series/443062/episodes/official":
			select {
			case <-first:
			case <-time.After(2 * time.Second):
				t.Error("TVDB blocked season lookup")
			}
			_, _ = io.WriteString(w, hindsgavlTVDBEpisodes)
		case "/find/tt30579835":
			_, _ = io.WriteString(w, `{"tv_results":[{"id":123}]}`)
		case "/tv/123":
			_, _ = io.WriteString(w, `{"name":"Jul på Hindsgavl"}`)
		case "/tv/123/season/1":
			if firstCalls.Add(1) == 1 {
				close(first)
			}
			_, _ = io.WriteString(w, `{"episodes":[{"episode_number":2,"name":"Dansk julemad"}]}`)
		case "/tv/123/season/2":
			_, _ = io.WriteString(w, `{"episodes":[{"episode_number":1,"name":"Vinterlys"}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	a := newAddon(config{TVDBKey: "key", TVDBBaseURL: server.URL, TMDBToken: "key", TMDBBaseURL: server.URL}, nil, cinemeta{base: server.URL, client: server.Client()})
	got, err := a.contentMeta(t.Context(), "series", "tt30579835")
	if err != nil || firstCalls.Load() != 1 || !bytes.Contains(got, []byte("Dansk julemad")) || !bytes.Contains(got, []byte("Vinterlys")) || !bytes.Contains(got, []byte("tt30579835:2:1")) {
		t.Fatalf("series page %s, %v", got, err)
	}
}

func TestTitleQueueSkipsHiddenAndRechecksKidsSnapshot(t *testing.T) {
	a := newAddon(config{KidsMode: true}, nil, cinemeta{})
	s, err := parseCatalogSnapshot([]byte(`{"catalogs":{"all":[{"id":"tt0000001","type":"movie"},{"id":"tt0000002","type":"movie"},{"id":"tt0000004","type":"series"}]}}`), "test")
	if err != nil {
		t.Fatal(err)
	}
	a.snapshot.Store(s)
	q := &titleQueue{jobs: make(chan titleRequest, 4), budget: prewarmBudget{limit: 1}}
	a.titleQueue = q
	ctx := context.WithValue(t.Context(), teenExclusions{}, map[string]bool{"tt0000001": true})
	a.queueTitlePages(ctx, "movie", []map[string]any{{"id": "tt0000001"}, {"id": "tt0000002"}, {"id": "tt0000003"}})
	if len(q.jobs) != 1 {
		t.Fatalf("queued %d", len(q.jobs))
	}
	job := <-q.jobs
	if job.id != "tt0000002" {
		t.Fatalf("hidden card queued: %s", job.id)
	}
	// A row that mixes films and series asks for each card's own kind.
	a.queueTitlePages(ctx, "", []map[string]any{{"id": "tt0000001", "type": "movie"}, {"id": "tt0000004", "type": "series"}})
	if len(q.jobs) != 1 {
		t.Fatalf("queued %d from a mixed row", len(q.jobs))
	}
	if mixed := <-q.jobs; mixed.id != "tt0000004" || mixed.kind != "series" {
		t.Fatalf("mixed row queued %s %s", mixed.kind, mixed.id)
	}
	a.snapshot.Store(nil)
	if q.warm(ctx, job) {
		t.Fatal("looked up a removed kids title")
	}
}

func TestTitlePartialSeasonIsNotPreloadedOrPersisted(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/series/tt30579835.json":
			_, _ = io.WriteString(w, hindsgavlCinemeta)
		case "/find/tt30579835":
			_, _ = io.WriteString(w, `{"tv_results":[{"id":123}]}`)
		case "/tv/123":
			_, _ = io.WriteString(w, `{"name":"Jul på Hindsgavl"}`)
		case "/tv/123/season/1":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	a := newAddon(config{TMDBBaseURL: provider.URL, TMDBToken: "test"}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	const key = "series:tt30579835"
	if _, err := a.loadTitlePage(t.Context(), "series", "tt30579835", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.metaCache.get(key); ok {
		t.Fatal("partial page cached by background worker")
	}
	b, err := a.contentMeta(t.Context(), "series", "tt30579835")
	if err != nil || !bytes.Contains(b, []byte("tt30579835:1:1")) {
		t.Fatalf("missing foreground fallback: %s %v", b, err)
	}
	if e := a.metaCache.entries[key]; e.complete || time.Until(e.until) > metaErrorCacheTTL || len(e.body) == 0 {
		t.Fatal("partial page should use short memory cache only")
	}
}

func TestTitlePrefetchCanBeDisabled(t *testing.T) {
	t.Setenv("STREMIO_TITLE_PREFETCH", "false")
	a := newAddon(config{}, nil, cinemeta{})
	startTitlePages(t.Context(), []*addon{a})
	if a.titleQueue != nil {
		t.Fatal("disabled queue started")
	}
}

func TestTitleUsesOnlyConfirmedCatalogIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, kind, external string
		finds                int32
	}{
		{"matching", "movie", "tt1234567", 0},
		{"wrong IMDb", "movie", "tt9999999", 1},
		{"wrong kind", "series", "tt1234567", 1},
		{"removed", "movie", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var finds atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/meta/movie/tt1234567.json":
					_, _ = io.WriteString(w, `{"meta":{"name":"Kysten"}}`)
				case "/find/tt1234567":
					finds.Add(1)
					_, _ = io.WriteString(w, `{"movie_results":[{"id":456}]}`)
				case "/movie/123":
					if tc.external == "" {
						http.NotFound(w, r)
						return
					}
					if !strings.Contains(r.URL.Query().Get("append_to_response"), "external_ids") {
						t.Error("missing identity check")
					}
					_, _ = fmt.Fprintf(w, `{"id":123,"external_ids":{"imdb_id":%q},"title":"Fra kataloget"}`, tc.external)
				case "/movie/456":
					_, _ = io.WriteString(w, `{"id":456,"title":"Fra opslag"}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			a := newAddon(config{TMDBBaseURL: server.URL, TMDBToken: "test"}, nil, cinemeta{base: server.URL, client: server.Client()})
			snapshot, err := parseCatalogSnapshot([]byte(fmt.Sprintf(`{"catalogs":{"all":[{"id":"tt1234567","tmdb_id":123,"type":%q}]}}`, tc.kind)), "test")
			if err != nil {
				t.Fatal(err)
			}
			a.snapshot.Store(snapshot)
			got, err := a.contentMeta(t.Context(), "movie", "tt1234567")
			expected := "Fra kataloget"
			if tc.finds != 0 {
				expected = "Fra opslag"
			}
			if err != nil || finds.Load() != tc.finds || !bytes.Contains(got, []byte(expected)) {
				t.Fatalf("page %s, error %v, find calls %d", got, err, finds.Load())
			}
		})
	}
}

func TestTitleNobodyKnowsIsNotLookedUpAgainAtOnce(t *testing.T) {
	var lookups atomic.Int32
	var down atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups.Add(1)
		if strings.HasPrefix(r.URL.Path, "/meta/") {
			if down.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, `{"movie_results":[{"id":5}],"tv_results":[]}`)
	}))
	defer provider.Close()
	a := newAddon(config{}, nil, cinemeta{base: provider.URL, client: provider.Client()})
	a.tmdb = newTMDBResolver(provider.URL, "token")
	ask := func() int {
		request := httptest.NewRequest(http.MethodGet, "/meta/series/tt1234567.json", nil)
		request.SetPathValue("type", "series")
		request.SetPathValue("id", "tt1234567.json")
		response := httptest.NewRecorder()
		a.meta(response, request)
		return response.Code
	}
	down.Store(true)
	if code := ask(); code != http.StatusBadGateway {
		t.Fatalf("while Cinemeta is down: HTTP %d, want 502", code)
	}
	down.Store(false)
	if code := ask(); code != http.StatusNotFound {
		t.Fatalf("a film asked for as a series: HTTP %d, want 404", code)
	}
	first := lookups.Load()
	for range 5 {
		ask()
	}
	if lookups.Load() != first {
		t.Fatalf("looked up %d more times", lookups.Load()-first)
	}
	a.metaCache.noteMissing("series:tt1234567", time.Now().Add(-2*titleMissTTL))
	ask()
	if lookups.Load() == first {
		t.Fatal("never looked up again")
	}
}
