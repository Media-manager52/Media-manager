package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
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

func TestStreamCacheEntriesExpireOnTime(t *testing.T) {
	key := "movie:tt0133093|dv:no"
	a := &addon{streamsCache: map[string]streamCacheEntry{
		key: {streams: []map[string]any{{"name": "stale"}}, until: time.Now().Add(-time.Nanosecond)},
	}}
	load, cached, err := a.startStreamLoad(t.Context(), key)
	if err != nil || load == nil || cached != nil {
		t.Fatalf("expired entry served: load=%v cached=%v err=%v", load, cached, err)
	}
	fresh := streamCacheEntry{streams: []map[string]any{{"name": "fresh"}}, until: time.Now().Add(time.Minute)}
	if !a.cacheStreams(key, load, fresh) {
		t.Fatal("fresh entry rejected")
	}
	a.finishStreamLoad(key, load)

	load, cached, err = a.startStreamLoad(t.Context(), key)
	if err != nil || load != nil || len(cached) != 1 || cached[0]["name"] != "fresh" {
		t.Fatalf("fresh entry not served: load=%v cached=%v err=%v", load, cached, err)
	}
	a.streamsMu.Lock()
	entry := a.streamsCache[key]
	entry.until = time.Now().Add(-time.Nanosecond)
	a.streamsCache[key] = entry
	a.streamsMu.Unlock()
	load, cached, err = a.startStreamLoad(t.Context(), key)
	if err != nil || load == nil || cached != nil {
		t.Fatalf("expired entry served: load=%v cached=%v err=%v", load, cached, err)
	}
	a.finishStreamLoad(key, load)
}

func TestStreamFailedSearchIsNotCachedAsSuccess(t *testing.T) {
	var searchCalls atomic.Int32
	fail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/streaming/search" {
			searchCalls.Add(1)
		}
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	defer fail.Close()
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Error("old upstream called after failure")
		http.Error(w, "unexpected", http.StatusInternalServerError)
	})
	a.mm = newMediaManager(fail.URL, "tok", fail.Client())
	for attempt := int32(1); attempt <= 2; attempt++ {
		if _, err := a.streamsFor(t.Context(), movie); err == nil {
			t.Fatalf("attempt %d succeeded", attempt)
		}
		if searchCalls.Load() != attempt {
			t.Fatalf("attempt %d: search calls = %d", attempt, searchCalls.Load())
		}
		a.streamsMu.Lock()
		entries, pending := len(a.streamsCache), len(a.streamLoads)
		a.streamsMu.Unlock()
		if entries != 0 || pending != 0 {
			t.Fatalf("attempt %d: cache=%d pending=%d", attempt, entries, pending)
		}
	}
}

func TestStreamCacheConcurrentReadWrite(t *testing.T) {
	a := &addon{streamsCache: map[string]streamCacheEntry{}}
	keys := []string{"movie:tt0133093|dv:no", "movie:tt0133093|dv:yes", "series:tt1:1:1|dv:no", "series:tt1:1:2|dv:yes"}
	entry := streamCacheEntry{
		streams: []map[string]any{{"behaviorHints": map[string]any{"filename": "Show.S01-GRP.mkv"}}},
		until:   time.Now().Add(time.Minute),
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 20 {
				key := keys[(g+i)%len(keys)]
				load, cached, err := a.startStreamLoad(t.Context(), key)
				if err != nil {
					t.Errorf("start: %v", err)
					return
				}
				if load == nil {
					if len(cached) == 0 {
						t.Error("empty cached list")
					}
					continue
				}
				a.cacheStreams(key, load, entry)
				a.finishStreamLoad(key, load)
			}
		})
	}
	for range 2 {
		wg.Go(func() {
			for range 20 {
				a.invalidateStreams()
				a.dropStreams(target{Kind: "movie", IMDb: "tt0133093"})
			}
		})
	}
	wg.Wait()
	a.streamsMu.Lock()
	defer a.streamsMu.Unlock()
	if len(a.streamsCache) > streamCacheLimit || len(a.streamLoads) != 0 {
		t.Fatalf("cache %d pending %d", len(a.streamsCache), len(a.streamLoads))
	}
}
