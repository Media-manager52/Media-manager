package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadyLibraryKeepsIndexerAlternativesWithoutPreparing(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	var searches, preparations atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search" {
			searches.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: []usenetRelease{
				{ID: choiceID, Title: "Alternative.2020.2160p.WEB-DL", Indexer: "OldBoys {DK}"},
				{ID: "22222222-2222-4222-8222-222222222222", Title: "Alternative.2020.1080p.WEB-DL", Indexer: "Other indexer"},
			}}})
			return
		}
		if r.Method == http.MethodPost {
			preparations.Add(1)
			http.Error(w, "listing sources must not prepare or acquire anything", http.StatusServiceUnavailable)
			return
		}
		mm.handler(t).ServeHTTP(w, r)
	}))
	defer upstream.Close()
	a.cfg.ReadyFirst = true
	a.cfg.UsenetEnabled = true
	a.cfg.UsenetStateDir = t.TempDir()
	a.cfg.MMBaseURL = upstream.URL
	a.mm.base = upstream.URL
	a.usenet = newUsenet(a)
	for _, selected := range []target{{Kind: "movie", IMDb: "tt0133093"}, {Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13}} {
		for range 2 { // Reopening the list must keep the choices and reuse search.
			streams, err := a.streamsFor(context.Background(), selected)
			if err != nil || len(streams) != 3 {
				t.Fatalf("ready file hid indexer alternatives: %v %v", streams, err)
			}
			if !strings.Contains(streams[0]["url"].(string), "/play/") || !strings.HasSuffix(streams[1]["url"].(string), "/usenet/"+choiceID) || !strings.HasSuffix(streams[2]["url"].(string), "/usenet/22222222-2222-4222-8222-222222222222") {
				t.Fatalf("ready library file or provider choices changed: %v", streams)
			}
		}
	}
	if searches.Load() != 2 || preparations.Load() != 0 {
		t.Fatalf("searches=%d preparations=%d", searches.Load(), preparations.Load())
	}
}

func TestReadySeasonPackKeepsVerifiedLibraryAlternativeVisible(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	var searches atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search" {
			searches.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: []usenetRelease{{ID: choiceID, Title: "Show.S05.2160p.WEB-DL", Indexer: "OldBoys {DK}"}}}})
			return
		}
		mm.handler(t).ServeHTTP(w, r)
	}))
	defer upstream.Close()
	a.mm.base = upstream.URL
	a.cfg.ReadyFirst, a.cfg.UsenetEnabled = true, true
	a.cfg.UsenetStateDir = t.TempDir()
	a.usenet = newUsenet(a)
	packPath := "/nuvio/saved-pack/Show.S05E13.mkv"
	full := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(packPath, "/")))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pack"), 0600); err != nil {
		t.Fatal(err)
	}
	a.usenet.history.Packs = []savedPack{{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13, Release: "Show.S05.1080p", URL: packPath, Path: packPath, PreparedAt: time.Now()}}
	streams, err := a.streamsFor(context.Background(), target{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13})
	if err != nil || len(streams) != 3 || searches.Load() != 1 {
		t.Fatalf("saved pack hid alternatives: %v %v searches=%d", streams, err, searches.Load())
	}
	if !strings.Contains(streams[0]["url"].(string), "/usenet/") || !strings.Contains(streams[1]["url"].(string), "/play/file-emhe/") || !strings.HasSuffix(streams[2]["url"].(string), "/usenet/"+choiceID) {
		t.Fatalf("ready source choices changed unexpectedly: %v", streams)
	}
}

func TestReadyFirstPrefersPreparedCopyBeforeHigherResolution(t *testing.T) {
	preparedTitle := "Example.2020.1080p.WEB-DL"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: []usenetRelease{
			{ID: "new", Title: "Example.2020.2160p.REMUX", Indexer: "Available"},
			{ID: "prepared", Title: preparedTitle, Indexer: "Available"},
		}}})
	}))
	defer upstream.Close()
	a := newAddon(config{ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir()}, newMediaManager(upstream.URL, "owner", upstream.Client()), cinemeta{})
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt0000001": {ID: "tt0000001", Name: "Example", ReleaseInfo: "2020"}}})
	a.usenet.rememberPrepared("/nuvio/Example.2020.1080p.WEB-DL/movie.mkv", preparedTitle)
	streams, err := a.usenet.search(context.Background(), target{Kind: "movie", IMDb: "tt0000001"})
	if err != nil || len(streams) != 2 || !strings.HasSuffix(streams[0]["url"].(string), "/usenet/prepared") || !strings.HasPrefix(streams[0]["name"].(string), "⚡ "+readyNow) || !strings.HasPrefix(streams[1]["name"].(string), "★ Anbefalet · 4K") {
		t.Fatalf("unprepared source outranked a ready copy: %v %v", streams, err)
	}
}

func TestSearchFailureKeepsReadyLibraryAndSeasonPack(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	var searches atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search" {
			searches.Add(1)
			http.Error(w, "search temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		mm.handler(t).ServeHTTP(w, r)
	}))
	defer upstream.Close()
	a.cfg.ReadyFirst, a.cfg.UsenetEnabled = true, true
	a.cfg.UsenetStateDir = t.TempDir()
	a.mm.base = upstream.URL
	a.usenet = newUsenet(a)
	packPath := "/nuvio/saved-pack/Show.S05E13.mkv"
	full := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(packPath, "/")))
	if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("pack"), 0600); err != nil {
		t.Fatal(err)
	}
	a.usenet.history.Packs = []savedPack{{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13, Release: "Show.S05.1080p", URL: packPath, Path: packPath, PreparedAt: time.Now()}}
	streams, err := a.streamsFor(context.Background(), target{Kind: "series", IMDb: "tt0388595", Season: 5, Episode: 13})
	if err != nil || len(streams) != 2 || searches.Load() != 1 {
		t.Fatalf("failed search hid ready sources: %v %v searches=%d", streams, err, searches.Load())
	}
	if !strings.Contains(streams[0]["url"].(string), "/usenet/") || !strings.Contains(streams[1]["url"].(string), "/play/file-emhe/") {
		t.Fatalf("ready sources changed after search failure: %v", streams)
	}
}

func TestReadyFirstStillSearchesWhenNoLibraryFileExists(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	var searches atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/streaming/search" {
			mm.handler(t).ServeHTTP(w, r)
			return
		}
		searches.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"releases": []usenetRelease{{ID: choiceID, Title: "Missing.2020.1080p", Indexer: "Available"}}}})
	}))
	defer upstream.Close()
	a.cfg.ReadyFirst = true
	a.cfg.UsenetEnabled = true
	a.cfg.MMBaseURL = upstream.URL
	a.mm.base = upstream.URL
	a.usenet = newUsenet(a)
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt9999999": {ID: "tt9999999", Name: "Missing", ReleaseInfo: "2020"}}})
	streams, err := a.streamsFor(context.Background(), target{Kind: "movie", IMDb: "tt9999999"})
	if err != nil || len(streams) != 1 || searches.Load() != 1 {
		t.Fatalf("missing title lost normal search: %v %v searches=%d", streams, err, searches.Load())
	}
}

func TestKidsSeekingChecksExactMediaWithoutReadingEntireLibrary(t *testing.T) {
	mm, root := fixture(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	server, a := newTestAddon(t, mm, root)
	a.cfg.KidsMode = true
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{"tt0388595": {ID: "tt0388595", Type: "series"}}})
	for range 2 {
		response, body := get(t, server.URL+"/"+testToken+"/play/file-emhe/episode.mkv", "Range", "bytes=2-4")
		if response.StatusCode != http.StatusPartialContent || body != "234" {
			t.Fatalf("approved episode did not play: %d %q", response.StatusCode, body)
		}
	}
	mm.mu.Lock()
	mediaReads, detailReads := mm.mediaReads, mm.detailReads
	mm.mu.Unlock()
	if mediaReads != 0 || detailReads != 1 {
		t.Fatalf("seeking read the full library or repeated metadata: library=%d detail=%d", mediaReads, detailReads)
	}
	// A cached identity must not grant playback after catalog removal.
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{}})
	response, _ := get(t, server.URL+"/"+testToken+"/play/file-emhe/episode.mkv", "Range", "bytes=2-4")
	if response.StatusCode != http.StatusNotFound {
		t.Fatal("cached media identity bypassed the current kids catalog")
	}
}
