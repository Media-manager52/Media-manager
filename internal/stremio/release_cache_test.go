package stremio

import (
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
