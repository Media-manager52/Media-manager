//go:build load

package stremio

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

func addonLoadEnvInt(name string, def int) int {
	if value := os.Getenv(name); value != "" {
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func TestLoadAddonConcurrentViewers(t *testing.T) {
	viewers := addonLoadEnvInt("LOAD_VIEWERS", 100)
	iterations := addonLoadEnvInt("LOAD_ITERATIONS", 10)
	maxHeapGrowth := uint64(addonLoadEnvInt("LOAD_MAX_HEAP_GROWTH_MB", 256)) << 20

	fixture := newAddonLoadFixture(t)
	defer fixture.close()

	baselineHeap := addonLoadHeapAlloc()
	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	backgroundCtx, stopBackground := context.WithCancel(context.Background())
	var background sync.WaitGroup
	background.Add(2)

	// Fake premeasure worker: exercises the per-title Danish-audio state that
	// premeasure updates while streams are being listed.
	go func() {
		defer background.Done()
		targets := []target{
			{Kind: "movie", IMDb: "tt9876543"},
			{Kind: "series", IMDb: "tt2222222", Season: 1, Episode: 1},
		}
		for i := 0; ; i++ {
			select {
			case <-backgroundCtx.Done():
				return
			default:
			}
			fixture.addon.recordLibraryDanish(targets[i%len(targets)], i%2 == 0)
			time.Sleep(2 * time.Millisecond)
		}
	}()

	// Fake catalog rebuild worker: invalidates the library and release caches
	// so catalog and stream requests keep re-reading shared state.
	go func() {
		defer background.Done()
		for {
			select {
			case <-backgroundCtx.Done():
				return
			default:
			}
			fixture.addon.mm.InvalidateLibrary()
			fixture.addon.invalidateRelease("Shared.2025.1080p.WEB-DL.H264-GRP")
			time.Sleep(5 * time.Millisecond)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	latencies, err := runAddonLoadRequests(ctx, fixture.viewerClient, fixture.endpoints, viewers, iterations)
	stopBackground()
	background.Wait()
	if err != nil {
		t.Fatalf("load requests failed: %v", err)
	}
	if len(latencies) == 0 {
		t.Fatal("no latencies recorded")
	}

	fixture.closeConnections()
	waitForAddonLoadGoroutines(t, baselineGoroutines, 20)
	afterHeap := addonLoadHeapAlloc()
	if afterHeap > baselineHeap && afterHeap-baselineHeap > maxHeapGrowth {
		t.Fatalf("addon heap grew by %d bytes (limit %d)", afterHeap-baselineHeap, maxHeapGrowth)
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := addonLoadPercentile(latencies, 0.50)
	p95 := addonLoadPercentile(latencies, 0.95)
	t.Logf("addon load: viewers=%d iterations=%d requests=%d p50=%s p95=%s heap_growth=%d goroutines=%d",
		viewers, iterations, len(latencies), p50, p95, int64(afterHeap)-int64(baselineHeap), baselineGoroutines)
}
