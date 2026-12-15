package stremio

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

const addonLoadTestToken = "load-test-token"

type addonLoadLibraryBackend struct {
	items []LibraryItem
}

func (s *addonLoadLibraryBackend) LoadLibrary(context.Context) ([]LibraryItem, error) {
	return s.items, nil
}

func (s *addonLoadLibraryBackend) LookupByIMDb(_ context.Context, kind, imdb string) (LibraryItem, bool, error) {
	for _, item := range s.items {
		if item.Kind != kind {
			continue
		}
		for _, id := range item.Identities {
			if id.Namespace == "imdb" && id.State == "verified" && id.Value == imdb {
				return item, true, nil
			}
		}
	}
	return LibraryItem{}, false, nil
}

type addonLoadFixture struct {
	addon        *addon
	baseURL      string
	endpoints    []string
	server       *httptest.Server
	mmServer     *httptest.Server
	cineServer   *httptest.Server
	viewerClient *http.Client
	mmClient     *http.Client
	cineClient   *http.Client
}

func newAddonLoadFixture(t *testing.T) *addonLoadFixture {
	t.Helper()
	newTransport := func() *http.Transport {
		return &http.Transport{
			MaxIdleConns:        256,
			MaxIdleConnsPerHost: 256,
			IdleConnTimeout:     100 * time.Millisecond,
			DisableCompression:  true,
		}
	}
	viewerClient := &http.Client{Transport: newTransport()}
	mmClient := &http.Client{Transport: newTransport()}
	cineClient := &http.Client{Transport: newTransport()}

	mmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/streaming/search":
			writeJSON(w, http.StatusOK, 0, map[string]any{
				"data": map[string]any{
					"providers": []map[string]any{{"name": "LoadIndexer", "state": "complete"}},
					"releases": []map[string]any{
						{
							"id":      "11111111-1111-4111-8111-111111111111",
							"title":   "Shared.2025.1080p.WEB-DL.H264-GRP",
							"indexer": "LoadIndexer",
							"facts": []map[string]any{
								{"name": "resolution", "values": []string{"1080p"}, "state": "observed"},
								{"name": "size", "values": []string{"3000000000"}, "state": "observed"},
								{"name": "subtitle_languages", "values": []string{"da"}, "state": "observed"},
							},
						},
					},
				},
			})
		default:
			writeJSON(w, http.StatusOK, 0, map[string]any{
				"data": map[string]any{
					"files":     []any{},
					"workflows": []any{},
					"seasons":   []any{},
				},
			})
		}
	}))
	cineServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, 0, map[string]any{
			"meta": map[string]any{
				"name":        "Load Shared",
				"year":        "2025",
				"releaseInfo": "2025",
				"poster":      "https://images.example.test/poster.jpg",
				"description": "Load test title",
				"genres":      []string{"Drama"},
				"imdbRating":  7.5,
				"runtime":     "120 min",
			},
		})
	}))

	backend := &addonLoadLibraryBackend{items: []LibraryItem{
		{
			ID:            "load-movie-1",
			Kind:          "movie",
			Title:         "Load Movie",
			Year:          2025,
			PlayableFiles: 1,
			Identities:    []LibraryIdentity{{Namespace: "imdb", Value: "tt1111111", State: "verified"}},
		},
		{
			ID:            "load-series-1",
			Kind:          "series",
			Title:         "Load Series",
			Year:          2025,
			PlayableFiles: 1,
			Identities:    []LibraryIdentity{{Namespace: "imdb", Value: "tt2222222", State: "verified"}},
		},
	}}
	mm := newMediaManager(mmServer.URL, "load-token", mmClient)
	mm.libraryBackend = backend

	dir := t.TempDir()
	a := newAddon(config{
		AddonToken:     addonLoadTestToken,
		PublicBaseURL:  "https://owner.example.test",
		UsenetEnabled:  true,
		UsenetStateDir: dir,
		AltMountRoot:   dir,
		ReadyFirst:     true,
	}, mm, cinemeta{base: cineServer.URL, client: cineClient})

	server := httptest.NewServer(a.routeMux())
	baseURL := server.URL + "/" + addonLoadTestToken
	f := &addonLoadFixture{
		addon:   a,
		baseURL: baseURL,
		endpoints: []string{
			baseURL + "/manifest.json",
			baseURL + "/catalog/movie/mm-movies.json",
			baseURL + "/catalog/series/mm-series.json",
			baseURL + "/meta/movie/tt9876543.json",
			baseURL + "/stream/movie/tt9876543.json",
		},
		server:       server,
		mmServer:     mmServer,
		cineServer:   cineServer,
		viewerClient: viewerClient,
		mmClient:     mmClient,
		cineClient:   cineClient,
	}

	// Warm up with a different title so the load target's stream cache starts cold.
	for _, endpoint := range []string{
		baseURL + "/manifest.json",
		baseURL + "/catalog/movie/mm-movies.json",
		baseURL + "/catalog/series/mm-series.json",
		baseURL + "/meta/movie/tt0000001.json",
		baseURL + "/stream/movie/tt0000001.json",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		status, _, _, err := addonLoadGet(ctx, viewerClient, endpoint)
		cancel()
		if err != nil || status != http.StatusOK {
			f.close()
			t.Fatalf("warmup %s: status=%d err=%v", endpoint, status, err)
		}
	}
	return f
}

func (f *addonLoadFixture) closeConnections() {
	f.viewerClient.CloseIdleConnections()
	f.mmClient.CloseIdleConnections()
	f.cineClient.CloseIdleConnections()
	f.server.CloseClientConnections()
	f.mmServer.CloseClientConnections()
	f.cineServer.CloseClientConnections()
}

func (f *addonLoadFixture) close() {
	f.closeConnections()
	f.server.Close()
	f.mmServer.Close()
	f.cineServer.Close()
}

func addonLoadGet(ctx context.Context, client *http.Client, targetURL string) (int, int64, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, time.Since(started), err
	}
	written, readErr := io.Copy(io.Discard, resp.Body)
	closeErr := resp.Body.Close()
	elapsed := time.Since(started)
	if readErr != nil {
		return resp.StatusCode, written, elapsed, readErr
	}
	if closeErr != nil {
		return resp.StatusCode, written, elapsed, closeErr
	}
	return resp.StatusCode, written, elapsed, nil
}

func runAddonLoadRequests(ctx context.Context, client *http.Client, endpoints []string, viewers, iterations int) ([]time.Duration, error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	latencies := make([][]time.Duration, viewers)
	errCh := make(chan error, viewers)
	for worker := 0; worker < viewers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			local := make([]time.Duration, 0, len(endpoints)*iterations)
			for iteration := 0; iteration < iterations; iteration++ {
				for _, endpoint := range endpoints {
					status, _, elapsed, err := addonLoadGet(ctx, client, endpoint)
					if err != nil {
						select {
						case errCh <- fmt.Errorf("worker %d %s: %w", worker, endpoint, err):
						default:
						}
						return
					}
					if status != http.StatusOK {
						select {
						case errCh <- fmt.Errorf("worker %d %s: status %d", worker, endpoint, status):
						default:
						}
						return
					}
					local = append(local, elapsed)
				}
			}
			latencies[worker] = local
		}(worker)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		return nil, err
	}
	total := make([]time.Duration, 0, viewers*len(endpoints)*iterations)
	for _, local := range latencies {
		total = append(total, local...)
	}
	return total, nil
}

func addonLoadPercentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := int(math.Ceil(p*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

func waitForAddonLoadGoroutines(t *testing.T, baseline, tolerance int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		runtime.GC()
		current := runtime.NumGoroutine()
		if current <= baseline+tolerance {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("addon goroutine leak: baseline=%d current=%d (tolerance %d)", baseline, current, tolerance)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func addonLoadHeapAlloc() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func TestAddonConcurrentSmoke(t *testing.T) {
	fixture := newAddonLoadFixture(t)
	defer fixture.close()

	baselineHeap := addonLoadHeapAlloc()
	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	latencies, err := runAddonLoadRequests(ctx, fixture.viewerClient, fixture.endpoints, 10, 2)
	if err != nil {
		t.Fatalf("concurrent addon requests: %v", err)
	}
	want := 10 * 2 * len(fixture.endpoints)
	if len(latencies) != want {
		t.Fatalf("recorded %d latencies, want %d", len(latencies), want)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	t.Logf("addon smoke: requests=%d p50=%s p95=%s", len(latencies),
		addonLoadPercentile(latencies, 0.50), addonLoadPercentile(latencies, 0.95))

	fixture.closeConnections()
	waitForAddonLoadGoroutines(t, baselineGoroutines, 10)
	if afterHeap := addonLoadHeapAlloc(); afterHeap > baselineHeap && afterHeap-baselineHeap > 64<<20 {
		t.Fatalf("addon heap grew by %d bytes", afterHeap-baselineHeap)
	}
}
