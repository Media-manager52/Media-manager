package altmount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamProbeReadsOnlyBoundedRanges(t *testing.T) {
	var calls atomic.Int32
	digest := sha256.Sum256([]byte("private-api-key"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/files/stream" || r.URL.Query().Get("path") != "/nuvio/episode.mkv" || r.URL.Query().Get("download_key") != hex.EncodeToString(digest[:]) {
			t.Error("wrong path or authentication")
		}
		if r.Header.Get("X-Api-Key") != "" {
			t.Error("API key unnecessarily exposed")
		}
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil || end-start != 511 {
			t.Errorf("unbounded range %q", r.Header.Get("Range"))
		}
		if start != 0 && start != 10000 && start != 20000 {
			t.Errorf("unexpected offset %d", start)
		}
		calls.Add(1)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/30000", start, end))
		w.Header().Set("Content-Length", "512")
		w.WriteHeader(206)
		_, _ = w.Write(make([]byte, 512))
	}))
	defer server.Close()
	client, _ := NewStreamClient(server.URL, "private-api-key", true, nil)
	result := client.Probe(context.Background(), "/nuvio/episode.mkv")
	if result.Status != "sampled" || result.Samples != 3 || calls.Load() != 3 {
		t.Fatalf("result=%+v calls=%d", result, calls.Load())
	}
	for _, bad := range []string{"/", "/nuvio/../secret", "http://other/file", "//other/file", "/nuvio/evil\\name"} {
		if client.Probe(context.Background(), bad).Status != "unavailable" {
			t.Fatalf("accepted %q", bad)
		}
	}
	if calls.Load() != 3 {
		t.Fatal("invalid path contacted AltMount")
	}
}

func TestStreamProbeRejectsTruncationAndHonorsDeadline(t *testing.T) {
	for _, mode := range []string{"truncated", "ignores_range", "deadline", "deadline_body"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "deadline" {
					<-r.Context().Done()
					return
				}
				if mode == "ignores_range" {
					w.WriteHeader(200)
					return
				}
				w.Header().Set("Content-Range", "bytes 0-511/30000")
				w.Header().Set("Content-Length", "512")
				w.WriteHeader(206)
				if mode == "deadline_body" {
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				_, _ = w.Write([]byte("short"))
			}))
			defer server.Close()
			client, _ := NewStreamClient(server.URL, "private", true, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			result := client.Probe(ctx, "/nuvio/episode.mkv")
			want := "unavailable"
			if mode == "truncated" {
				want = "incomplete"
			}
			if result.Status != want || result.Samples != 0 {
				t.Fatalf("result=%+v", result)
			}
		})
	}
}

func TestStreamClientFileHealthStatusMatchesExactPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-API-Key") != "private-api-key" {
			t.Errorf("unexpected health request: %s key=%q", r.URL, r.Header.Get("X-API-Key"))
		}
		if r.URL.Query().Get("search") != "episode.mkv" {
			t.Errorf("search=%q want episode.mkv", r.URL.Query().Get("search"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":[{"file_path":"nuvio/Other/episode.mkv","status":"healthy"},{"file_path":"nuvio/Release/episode.mkv","status":"degraded"}]}`))
	}))
	defer server.Close()
	client, _ := NewStreamClient(server.URL, "private-api-key", true, nil)
	status, err := client.FileHealthStatus(context.Background(), "/nuvio/Release/episode.mkv")
	if err != nil || status != "degraded" {
		t.Fatalf("status=%q err=%v", status, err)
	}
	status, err = client.FileHealthStatus(context.Background(), "/nuvio/Missing/episode.mkv")
	if err != nil || status != "" {
		t.Fatalf("missing status=%q err=%v", status, err)
	}
	if _, err := client.FileHealthStatus(context.Background(), "/nuvio/../escape.mkv"); err == nil {
		t.Fatal("expected invalid path to be rejected")
	}
}
