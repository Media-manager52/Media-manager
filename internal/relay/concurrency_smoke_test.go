package relay

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"sort"
	"sync"
	"testing"
	"time"
)

const (
	relayLoadPayloadSize = 1 << 20
	relayLoadRangeSize   = 64 << 10
)

type relayLoadFixture struct {
	payload        []byte
	upstream       *httptest.Server
	relayServer    *httptest.Server
	viewerClient   *http.Client
	upstreamClient *http.Client
	baseURL        string
}

func newRelayLoadFixture(t *testing.T) *relayLoadFixture {
	t.Helper()
	payload := bytes.Repeat([]byte("0123456789abcdef"), relayLoadPayloadSize/16)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "video.mp4", time.Unix(0, 0), bytes.NewReader(payload))
	}))
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		upstream.Close()
		t.Fatal(err)
	}

	newTransport := func() *http.Transport {
		return &http.Transport{
			MaxIdleConns:        256,
			MaxIdleConnsPerHost: 256,
			IdleConnTimeout:     100 * time.Millisecond,
			DisableCompression:  true,
		}
	}
	upstreamClient := &http.Client{Transport: newTransport()}
	relayHandler := New(upstreamURL)
	relayHandler.Client = upstreamClient
	relayHandler.Window = 2 * time.Second
	relayHandler.retryEvery = 5 * time.Millisecond
	relayServer := httptest.NewServer(relayHandler)
	viewerClient := &http.Client{Transport: newTransport()}

	f := &relayLoadFixture{
		payload:        payload,
		upstream:       upstream,
		relayServer:    relayServer,
		viewerClient:   viewerClient,
		upstreamClient: upstreamClient,
		baseURL:        relayServer.URL,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status, written, _, err := relayLoadRangeGet(ctx, viewerClient, f.baseURL+"/video.mp4", 0, relayLoadRangeSize)
	if err != nil || status != http.StatusPartialContent || written != relayLoadRangeSize {
		f.close()
		t.Fatalf("relay warmup: status=%d written=%d err=%v", status, written, err)
	}
	return f
}

func (f *relayLoadFixture) closeConnections() {
	f.viewerClient.CloseIdleConnections()
	f.upstreamClient.CloseIdleConnections()
	f.relayServer.CloseClientConnections()
	f.upstream.CloseClientConnections()
}

func (f *relayLoadFixture) close() {
	f.closeConnections()
	f.relayServer.Close()
	f.upstream.Close()
}

func relayLoadRangeGet(ctx context.Context, client *http.Client, targetURL string, start, size int) (int, int64, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+size-1))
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

func runRelayLoadRanges(ctx context.Context, client *http.Client, targetURL string, payloadSize, rangeSize, viewers, iterations int) ([]time.Duration, error) {
	blocks := payloadSize / rangeSize
	if blocks < 1 {
		return nil, fmt.Errorf("payload %d smaller than range %d", payloadSize, rangeSize)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	latencies := make([][]time.Duration, viewers)
	errCh := make(chan error, viewers)
	for worker := 0; worker < viewers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			local := make([]time.Duration, 0, iterations)
			for iteration := 0; iteration < iterations; iteration++ {
				block := (worker*iterations + iteration) % blocks
				offset := block * rangeSize
				status, written, elapsed, err := relayLoadRangeGet(ctx, client, targetURL+"/video.mp4", offset, rangeSize)
				if err != nil {
					select {
					case errCh <- fmt.Errorf("worker %d iteration %d: %w", worker, iteration, err):
					default:
					}
					return
				}
				if status != http.StatusPartialContent {
					select {
					case errCh <- fmt.Errorf("worker %d iteration %d: status %d", worker, iteration, status):
					default:
					}
					return
				}
				if written != int64(rangeSize) {
					select {
					case errCh <- fmt.Errorf("worker %d iteration %d: wrote %d bytes, want %d", worker, iteration, written, rangeSize):
					default:
					}
					return
				}
				local = append(local, elapsed)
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
	total := make([]time.Duration, 0, viewers*iterations)
	for _, local := range latencies {
		total = append(total, local...)
	}
	return total, nil
}

func relayLoadPercentile(sorted []time.Duration, p float64) time.Duration {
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

func waitForRelayLoadGoroutines(t *testing.T, baseline, tolerance int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		runtime.GC()
		current := runtime.NumGoroutine()
		if current <= baseline+tolerance {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("relay goroutine leak: baseline=%d current=%d (tolerance %d)", baseline, current, tolerance)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func relayLoadHeapAlloc() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func TestRelayConcurrentRangeSmoke(t *testing.T) {
	fixture := newRelayLoadFixture(t)
	defer fixture.close()

	baselineHeap := relayLoadHeapAlloc()
	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	latencies, err := runRelayLoadRanges(ctx, fixture.viewerClient, fixture.baseURL, len(fixture.payload), relayLoadRangeSize, 10, 2)
	if err != nil {
		t.Fatalf("concurrent relay range requests: %v", err)
	}
	want := 10 * 2
	if len(latencies) != want {
		t.Fatalf("recorded %d latencies, want %d", len(latencies), want)
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	t.Logf("relay smoke: requests=%d p50=%s p95=%s", len(latencies),
		relayLoadPercentile(latencies, 0.50), relayLoadPercentile(latencies, 0.95))

	fixture.closeConnections()
	waitForRelayLoadGoroutines(t, baselineGoroutines, 10)
	if afterHeap := relayLoadHeapAlloc(); afterHeap > baselineHeap && afterHeap-baselineHeap > 64<<20 {
		t.Fatalf("relay heap grew by %d bytes", afterHeap-baselineHeap)
	}
}
