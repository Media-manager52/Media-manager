package stremio

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type spyReaderFromWriter struct {
	*httptest.ResponseRecorder
	readFromCalls int
	sawDirectFile bool
	sawNestedLR   bool
}

func (s *spyReaderFromWriter) ReadFrom(r io.Reader) (int64, error) {
	s.readFromCalls++
	if lr, ok := r.(*io.LimitedReader); ok {
		if _, isFile := lr.R.(*os.File); isFile {
			s.sawDirectFile = true
		}
		if _, isNested := lr.R.(*io.LimitedReader); isNested {
			s.sawNestedLR = true
		}
	}
	return io.Copy(s.ResponseRecorder, r)
}

// TestCountingWriterRestoresSendfileSingleLimitedReader proves ReadFrom passes
// a single-layer *io.LimitedReader wrapping *os.File (what Go's sendfile(2)
// path requires) across 4 MiB chunks while recording TTFB, size and total bytes.
func TestCountingWriterRestoresSendfileSingleLimitedReader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.mkv")
	payload := bytes.Repeat([]byte("0123456789abcdef"), (5<<20)/16) // 5 MiB -> 2 sendfile chunks
	if err := os.WriteFile(path, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	spy := &spyReaderFromWriter{ResponseRecorder: httptest.NewRecorder()}
	var ttfb int64
	var gotTotal int64
	cw := &countingWriter{
		ResponseWriter: spy,
		startedAt:      time.Now().Add(-15 * time.Millisecond),
		onTotal:        func(total int64) { gotTotal = total },
		onFirstByte:    func(ms int64) { ttfb = ms },
		report:         func(int64, bool) {},
	}

	req := httptest.NewRequest(http.MethodGet, "/play/1/video.mkv", nil)
	req.Header.Set("Range", "bytes=1024-4718591") // 4.5 MiB - 1024 bytes
	info, _ := f.Stat()
	http.ServeContent(cw, req, "video.mkv", info.ModTime(), f)

	wantLen := int64(4718591 - 1024 + 1)
	if spy.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", spy.Code)
	}
	if int64(spy.Body.Len()) != wantLen || cw.sent != wantLen {
		t.Fatalf("sent=%d body=%d want=%d", cw.sent, spy.Body.Len(), wantLen)
	}
	if !bytes.Equal(spy.Body.Bytes(), payload[1024:4718592]) {
		t.Fatal("byte range payload mismatch")
	}
	if !spy.sawDirectFile || spy.sawNestedLR || spy.readFromCalls < 2 {
		t.Fatalf("sendfile invariants failed: calls=%d directFile=%v nestedLR=%v", spy.readFromCalls, spy.sawDirectFile, spy.sawNestedLR)
	}
	if ttfb < 1 || gotTotal != int64(len(payload)) {
		t.Fatalf("telemetry mismatch: ttfb=%d total=%d wantTotal=%d", ttfb, gotTotal, len(payload))
	}
}

// TestRawSearchCacheSharesUpstreamSearchAcrossDeviceAndDV proves two viewers
// with different device and Dolby Vision settings trigger only one upstream
// /api/v1/streaming/search call while receiving preference-tailored cards.
func TestRawSearchCacheSharesUpstreamSearchAcrossDeviceAndDV(t *testing.T) {
	var searchCalls atomic.Int32
	mmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/streaming/search":
			searchCalls.Add(1)
			writeJSON(w, http.StatusOK, 0, map[string]any{
				"data": map[string]any{
					"providers": []map[string]any{{"name": "NZBgeek", "state": "complete"}},
					"releases": []map[string]any{
						{
							"id": "11111111-1111-4111-8111-111111111111", "title": "Shared.2025.2160p.WEB-DL.DV.H265-GRP", "indexer": "NZBgeek",
							"facts": []map[string]any{
								{"name": "media_measured", "values": []string{"measured"}, "state": "observed"},
								{"name": "resolution", "values": []string{"2160p"}, "state": "observed"},
								{"name": "dv_profile", "values": []string{"5"}, "state": "observed"},
								{"name": "size", "values": []string{"12000000000"}, "state": "observed"},
								{"name": "subtitle_languages", "values": []string{"da"}, "state": "observed"},
							},
						},
						{
							"id": "22222222-2222-4222-8222-222222222222", "title": "Shared.2025.1080p.WEB-DL.H264-GRP", "indexer": "NZBgeek",
							"facts": []map[string]any{
								{"name": "resolution", "values": []string{"1080p"}, "state": "observed"},
								{"name": "size", "values": []string{"3000000000"}, "state": "observed"},
								{"name": "subtitle_languages", "values": []string{"da"}, "state": "observed"},
							},
						},
					},
				},
			})
		case r.URL.Path == "/api/v1/media":
			writeJSON(w, http.StatusOK, 0, map[string]any{"data": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mmServer.Close()

	cine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, 0, map[string]any{"meta": map[string]any{"name": "Shared", "year": "2025"}})
	}))
	defer cine.Close()

	dir := t.TempDir()
	a := newAddon(config{
		AddonToken:     testToken,
		PublicBaseURL:  "https://owner.example.test",
		UsenetEnabled:  true,
		UsenetStateDir: dir,
		AltMountRoot:   dir,
		ReadyFirst:     true,
	}, newMediaManager(mmServer.URL, "tok", mmServer.Client()), cinemeta{base: cine.URL, client: cine.Client()})

	targetMovie := target{Kind: "movie", IMDb: "tt9876543"}
	ctx4K := withViewer(context.Background(), requestViewer{Name: "TV4K", Profile: "main", Device: Device4K, DolbyVision: DolbyVisionYes})
	ctxHD := withViewer(context.Background(), requestViewer{Name: "TVHD", Profile: "main", Device: DeviceHD, DolbyVision: DolbyVisionNo})

	streams4K, err := a.streamsFor(ctx4K, targetMovie)
	if err != nil || len(streams4K) == 0 {
		t.Fatalf("4K viewer streams = %d, err=%v", len(streams4K), err)
	}
	streamsHD, err := a.streamsFor(ctxHD, targetMovie)
	if err != nil || len(streamsHD) == 0 {
		t.Fatalf("HD viewer streams = %d, err=%v", len(streamsHD), err)
	}
	if got := searchCalls.Load(); got != 1 {
		t.Fatalf("upstream /api/v1/streaming/search calls = %d, want 1 shared across device/DV viewers", got)
	}
	// HD + no-DV viewer must not receive the DV profile-5-only 4K card.
	for _, card := range streamsHD {
		if hints, _ := card["behaviorHints"].(map[string]any); hints != nil {
			if fn, _ := hints["filename"].(string); fn == "Shared.2025.2160p.WEB-DL.DV.H265-GRP.mkv" {
				t.Fatalf("non-DV HD viewer received DV-only 4K card: %+v", card)
			}
		}
	}

	// Invalidating a release clears the raw cache so a subsequent search re-fetches.
	a.invalidateRelease("Shared.2025.1080p.WEB-DL.H264-GRP")
	if _, err := a.streamsFor(ctx4K, targetMovie); err != nil {
		t.Fatal(err)
	}
	if got := searchCalls.Load(); got != 2 {
		t.Fatalf("after invalidateRelease, upstream calls = %d, want 2", got)
	}
}

type stubLibraryBackend struct {
	items       []LibraryItem
	loadCalls   int
	lookupCalls int
}

func (s *stubLibraryBackend) LoadLibrary(context.Context) ([]LibraryItem, error) {
	s.loadCalls++
	return s.items, nil
}

func (s *stubLibraryBackend) LookupByIMDb(_ context.Context, kind, imdb string) (LibraryItem, bool, error) {
	s.lookupCalls++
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

// TestMediaManagerUsesDirectLibraryBackendWhenWired proves Library() and
// Lookup() skip HTTP paging completely when LibraryBackend is injected.
func TestMediaManagerUsesDirectLibraryBackendWhenWired(t *testing.T) {
	var httpCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpCalls.Add(1)
		http.Error(w, "should not be called over HTTP", http.StatusInternalServerError)
	}))
	defer srv.Close()

	backend := &stubLibraryBackend{
		items: []LibraryItem{
			{
				ID:            "m-1",
				Kind:          "movie",
				Title:         "Druk",
				Year:          2020,
				PlayableFiles: 1,
				Identities:    []LibraryIdentity{{Namespace: "imdb", Value: "tt10288566", State: "verified"}},
			},
		},
	}
	mm := newMediaManager(srv.URL, "tok", srv.Client())
	mm.libraryBackend = backend

	idx, err := mm.Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.items) != 1 || idx.byIMDb["tt10288566"].Title != "Druk" || idx.byIMDb["tt10288566"].PlayableFiles != 1 {
		t.Fatalf("library index = %+v", idx)
	}
	found, ok, err := mm.Lookup(context.Background(), "movie", "tt10288566")
	if err != nil || !ok || found.Title != "Druk" {
		t.Fatalf("Lookup = %+v, %v, %v", found, ok, err)
	}
	if httpCalls.Load() != 0 || backend.loadCalls != 1 || backend.lookupCalls != 1 {
		t.Fatalf("httpCalls=%d loadCalls=%d lookupCalls=%d", httpCalls.Load(), backend.loadCalls, backend.lookupCalls)
	}
}
