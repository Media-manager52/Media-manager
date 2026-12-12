package stremio

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestStreamCacheCapacity(t *testing.T) {
	for _, expired := range []bool{false, true} {
		a := &addon{streamsCache: map[string]streamCacheEntry{}}
		now := time.Now()
		for i := range streamCacheLimit {
			until := now.Add(time.Hour + time.Duration(i)*time.Minute)
			if expired && i < 10 {
				until = now.Add(-time.Second)
			}
			a.streamsCache[strconv.Itoa(i)] = streamCacheEntry{until: until}
		}
		a.cacheStreams("extra", &streamLoad{}, streamCacheEntry{until: now.Add(time.Minute)})
		want := streamCacheLimit
		if expired {
			want -= 9
		}
		if len(a.streamsCache) != want || !a.streamsCache["0"].until.IsZero() || a.streamsCache["extra"].until.IsZero() {
			t.Fatal(len(a.streamsCache))
		}
	}
}

func TestStreamLoadInvalidation(t *testing.T) {
	for _, all := range []bool{false, true} {
		a := &addon{streamsCache: map[string]streamCacheEntry{}}
		key := "movie:tt0133093|dv:no"
		load, _, _ := a.startStreamLoad(t.Context(), key)
		other, _, _ := a.startStreamLoad(t.Context(), "movie:tt1234567")
		if all {
			a.invalidateStreams()
		} else {
			a.dropStreams(target{Kind: "movie", IMDb: "tt0133093"})
		}
		entry := streamCacheEntry{until: time.Now().Add(time.Hour)}
		a.cacheStreams(key, load, entry)
		a.cacheStreams("movie:tt1234567", other, entry)
		a.finishStreamLoad(key, load)
		a.finishStreamLoad("movie:tt1234567", other)
		if _, ok := a.streamsCache[key]; ok {
			t.Fatal("stale list returned")
		}
		if _, ok := a.streamsCache["movie:tt1234567"]; ok == all {
			t.Fatal("wrong invalidation scope")
		}
	}
}

func TestStreamWaitCanCancel(t *testing.T) {
	a := &addon{}
	load, _, _ := a.startStreamLoad(t.Context(), "key")
	defer a.finishStreamLoad("key", load)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := a.startStreamLoad(ctx, "key"); err != context.DeadlineExceeded {
		t.Fatal(err)
	}
}

func TestTVConcurrentOpens(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	a.cfg.ReadyFirst = true
	movie := target{Kind: "movie", IMDb: "tt0133093"}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 32 {
		wg.Go(func() {
			<-start
			cards, err := a.streamsFor(t.Context(), movie)
			if err != nil || len(cards) == 0 {
				t.Errorf("cards %d, err %v", len(cards), err)
			}
		})
	}
	close(start)
	wg.Wait()
	mm.mu.Lock()
	defer mm.mu.Unlock()
	if mm.mediaReads != 1 || mm.detailReads != 1 || len(a.streamLoads) != 0 {
		t.Fatalf("reads %d details %d pending %d", mm.mediaReads, mm.detailReads, len(a.streamLoads))
	}
}
