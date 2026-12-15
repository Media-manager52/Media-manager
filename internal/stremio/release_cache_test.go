package stremio

import (
	"sync"
	"testing"
	"time"
)

func TestReleaseCacheAcrossEpisodesAndLoads(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	entry := func(name string) streamCacheEntry {
		return streamCacheEntry{streams: []map[string]any{{"behaviorHints": map[string]any{"filename": name + ".mkv"}}}, until: time.Now().Add(time.Minute)}
	}
	bad := entry("Show.S01-GRP")
	good := entry("Show.S02-GRP")
	for _, key := range []string{"series:tt1:1:1", "series:tt1:1:2|dv:no", "series:tt1:1:3|dv:yes"} {
		a.streamsCache[key] = bad
	}
	a.streamsCache["other"] = good
	first, _, _ := a.startStreamLoad(t.Context(), "first")
	second, _, _ := a.startStreamLoad(t.Context(), "second")
	a.usenet.markReleaseDead("index|show|1|grp", "index", "Show S01 GRP")
	a.cacheStreams("first", first, bad)
	a.cacheStreams("second", second, good)
	a.finishStreamLoad("first", first)
	a.finishStreamLoad("second", second)
	if len(a.streamsCache) != 2 || a.streamsCache["other"].until.IsZero() || a.streamsCache["second"].until.IsZero() {
		t.Fatal(a.streamsCache)
	}
	a.usenet.blockRelease("index|show|2|grp", "index", "Show.S02-GRP")
	if len(a.streamsCache) != 0 {
		t.Fatal("temporary block left stale cards")
	}
}

func TestReleaseCacheInvalidationAcrossViewerVariantsAndLoads(t *testing.T) {
	a := &addon{streamsCache: map[string]streamCacheEntry{}}
	entry := func(name string) streamCacheEntry {
		return streamCacheEntry{
			streams: []map[string]any{{"behaviorHints": map[string]any{"filename": name + ".mkv"}}},
			until:   time.Now().Add(time.Minute),
		}
	}
	bad := entry("Show.S01-GRP")
	good := entry("Other.S01-GRP")
	for _, key := range []string{"series:tt1:1:1|dv:no", "series:tt1:1:2|dv:yes"} {
		a.streamsCache[key] = bad
	}
	a.streamsCache["other"] = good
	first, _, _ := a.startStreamLoad(t.Context(), "first")
	second, _, _ := a.startStreamLoad(t.Context(), "second")

	a.invalidateRelease("Show.S01-GRP")
	if len(a.streamsCache) != 1 {
		t.Fatalf("cache size %d, want only unrelated entry", len(a.streamsCache))
	}
	if a.cacheStreams("first", first, bad) {
		t.Fatal("invalidated release was cached")
	}
	if !a.cacheStreams("second", second, good) {
		t.Fatal("unrelated release was rejected")
	}
	a.finishStreamLoad("first", first)
	a.finishStreamLoad("second", second)
	if _, ok := a.streamsCache["first"]; ok {
		t.Fatal("invalidated in-flight load filled the cache")
	}
	if _, ok := a.streamsCache["second"]; !ok {
		t.Fatal("unrelated in-flight load was not cached")
	}
}

func TestReleaseCacheEmptyTitleInvalidatesAll(t *testing.T) {
	a := &addon{streamsCache: map[string]streamCacheEntry{}}
	good := streamCacheEntry{
		streams: []map[string]any{{"behaviorHints": map[string]any{"filename": "Other.S01-GRP.mkv"}}},
		until:   time.Now().Add(time.Minute),
	}
	a.streamsCache["other"] = good
	load, _, _ := a.startStreamLoad(t.Context(), "active")
	a.invalidateRelease("")
	if len(a.streamsCache) != 0 {
		t.Fatalf("cache size %d, want 0", len(a.streamsCache))
	}
	if a.cacheStreams("active", load, good) {
		t.Fatal("stale load filled the cache after global invalidation")
	}
	a.finishStreamLoad("active", load)
}

func TestReleaseCacheConcurrentInvalidation(t *testing.T) {
	a := &addon{streamsCache: map[string]streamCacheEntry{}}
	bad := streamCacheEntry{
		streams: []map[string]any{{"behaviorHints": map[string]any{"filename": "Show.S01-GRP.mkv"}}},
		until:   time.Now().Add(time.Minute),
	}
	good := streamCacheEntry{
		streams: []map[string]any{{"behaviorHints": map[string]any{"filename": "Other.S01-GRP.mkv"}}},
		until:   time.Now().Add(time.Minute),
	}
	keys := []string{"series:tt1:1:1|dv:no", "series:tt1:1:2|dv:yes", "series:tt1:1:3|dv:no"}
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Go(func() {
			for i := range 20 {
				key := keys[(g+i)%len(keys)]
				load, _, err := a.startStreamLoad(t.Context(), key)
				if err != nil {
					t.Errorf("start: %v", err)
					return
				}
				if load == nil {
					continue
				}
				entry := good
				if (g+i)%2 == 0 {
					entry = bad
				}
				a.cacheStreams(key, load, entry)
				a.finishStreamLoad(key, load)
			}
		})
	}
	for range 2 {
		wg.Go(func() {
			for range 20 {
				a.invalidateRelease("Show.S01-GRP")
				a.invalidateRelease("")
			}
		})
	}
	wg.Wait()
	a.invalidateRelease("Show.S01-GRP")
	a.streamsMu.Lock()
	defer a.streamsMu.Unlock()
	if len(a.streamLoads) != 0 || len(a.streamsCache) > streamCacheLimit {
		t.Fatalf("pending %d cache %d", len(a.streamLoads), len(a.streamsCache))
	}
	for key, cached := range a.streamsCache {
		for _, card := range cached.streams {
			if streamReleaseKey(card) == normalizeReleaseTitle("Show.S01-GRP") {
				t.Fatalf("invalidated release remained under %s", key)
			}
		}
	}
}
