package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestSourceProbeIsBoundedCachedAndNeverAcquires(t *testing.T) {
	store := openMovieSearchTestStore(t)
	ctx := context.Background()
	integration, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "altmount", Name: "Probe client", Config: json.RawMessage(`{"base_url":"http://altmount:8080","authentication":"anonymous_admin","allow_http":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Pool.Exec(ctx, `UPDATE integration_instances SET enabled=(id=$1) WHERE kind='altmount'`, integration.ID.String()); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	entered, release := make(chan struct{}, 4), make(chan struct{})
	p := &StreamPreparer{Browse: &BrowseService{Search: &SearchService{Store: store}}, APIKey: "private", Transport: oldBoysAcquisitionTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/api/files/stream" {
			t.Errorf("unexpected acquisition request: %s %s", r.Method, r.URL.Path)
		}
		calls.Add(1)
		var start, end int
		_, _ = fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end)
		if start == 0 {
			entered <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/30000", start, end)}, "Content-Length": {"512"}}, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 512))), Request: r}, nil
	})}
	finished := make(chan SourceProbeResult, 4)
	for i := range 4 {
		go func(i int) { finished <- p.Probe(ctx, fmt.Sprintf("/nuvio/file-%d.mkv", i)) }(i)
	}
	for range 4 {
		<-entered
	}
	if result := p.Probe(ctx, "/nuvio/overflow.mkv"); result.Status != "unavailable" {
		t.Fatalf("exceeded concurrency: %+v", result)
	}
	close(release)
	for range 4 {
		if result := <-finished; result.Status != "sampled" || result.Samples != 3 {
			t.Fatalf("probe=%+v", result)
		}
	}
	if result := p.Probe(ctx, "/nuvio/file-0.mkv"); result.Status != "sampled" || calls.Load() != 12 {
		t.Fatalf("sample not cached: %+v calls=%d", result, calls.Load())
	}
}

func TestFileHealthReadsAndCachesAltMountStatus(t *testing.T) {
	store := openMovieSearchTestStore(t)
	ctx := context.Background()
	integration, err := store.CreateIntegration(ctx, postgres.Integration{Kind: "altmount", Name: "Health client", Config: json.RawMessage(`{"base_url":"http://altmount:8080","authentication":"anonymous_admin","allow_http":true}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Pool.Exec(ctx, `UPDATE integration_instances SET enabled=(id=$1) WHERE kind='altmount'`, integration.ID.String()); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	p := &StreamPreparer{Browse: &BrowseService{Search: &SearchService{Store: store}}, APIKey: "private", Transport: oldBoysAcquisitionTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/api/health" || r.Header.Get("X-API-Key") != "private" {
			t.Errorf("unexpected health request: %s %s key=%q", r.Method, r.URL.Path, r.Header.Get("X-API-Key"))
		}
		calls.Add(1)
		body := `{"success":true,"data":[{"file_path":"nuvio/Release/ep.mkv","status":"degraded"}]}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	if got := p.FileHealth(ctx, "/nuvio/Release/ep.mkv"); got.Status != "degraded" {
		t.Fatalf("FileHealth = %+v, want degraded", got)
	}
	if got := p.FileHealth(ctx, "/nuvio/Release/ep.mkv"); got.Status != "degraded" || calls.Load() != 1 {
		t.Fatalf("FileHealth not cached: %+v calls=%d", got, calls.Load())
	}
	if got := p.FileHealth(ctx, "/nuvio/Other/ep.mkv"); got.Status != "unknown" {
		t.Fatalf("unlisted FileHealth = %+v, want unknown", got)
	}
}
