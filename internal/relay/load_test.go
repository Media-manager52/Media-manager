//go:build load

package relay

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"testing"
	"time"
)

func relayLoadEnvInt(name string, def int) int {
	if value := os.Getenv(name); value != "" {
		if n, err := strconv.Atoi(value); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func TestLoadRelayConcurrentRangeReads(t *testing.T) {
	viewers := relayLoadEnvInt("LOAD_VIEWERS", 100)
	iterations := relayLoadEnvInt("LOAD_ITERATIONS", 10)
	maxHeapGrowth := uint64(relayLoadEnvInt("LOAD_MAX_HEAP_GROWTH_MB", 256)) << 20

	fixture := newRelayLoadFixture(t)
	defer fixture.close()

	baselineHeap := relayLoadHeapAlloc()
	runtime.GC()
	baselineGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	latencies, err := runRelayLoadRanges(ctx, fixture.viewerClient, fixture.baseURL, len(fixture.payload), relayLoadRangeSize, viewers, iterations)
	if err != nil {
		t.Fatalf("relay load requests failed: %v", err)
	}
	if len(latencies) == 0 {
		t.Fatal("no latencies recorded")
	}

	fixture.closeConnections()
	waitForRelayLoadGoroutines(t, baselineGoroutines, 20)
	afterHeap := relayLoadHeapAlloc()
	if afterHeap > baselineHeap && afterHeap-baselineHeap > maxHeapGrowth {
		t.Fatalf("relay heap grew by %d bytes (limit %d)", afterHeap-baselineHeap, maxHeapGrowth)
	}

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := relayLoadPercentile(latencies, 0.50)
	p95 := relayLoadPercentile(latencies, 0.95)
	t.Logf("relay load: viewers=%d iterations=%d requests=%d p50=%s p95=%s heap_growth=%d goroutines=%d",
		viewers, iterations, len(latencies), p50, p95, int64(afterHeap)-int64(baselineHeap), baselineGoroutines)
}
