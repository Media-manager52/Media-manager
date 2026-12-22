package stremio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const rawSearchReleaseTitle = "Matrix.1999.1080p.WEB-DL-GRP"

func writeRawSearchRelease(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, 0, map[string]any{
		"data": map[string]any{
			"providers": []map[string]any{{"name": "Fixture", "state": "complete"}},
			"releases": []map[string]any{{
				"id":      choiceID,
				"title":   rawSearchReleaseTitle,
				"indexer": "Fixture",
				"facts":   []map[string]any{{"name": "resolution", "values": []string{"1080p"}, "state": "observed"}},
			}},
		},
	})
}

func TestRawSearchCacheEntriesExpireOnTime(t *testing.T) {
	var calls atomic.Int32
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		writeRawSearchRelease(w)
	})
	key := movie.Kind + ":" + movie.stremioID()
	a.usenet.rawMu.Lock()
	a.usenet.rawCache = map[string]rawSearchEntry{key: {
		entries: []streamEntry{{release: usenetRelease{Title: "Stale.Release.2020"}}},
		until:   time.Now().Add(-time.Second),
	}}
	a.usenet.rawMu.Unlock()

	entries, err := a.usenet.sharedRawSearchEntries(t.Context(), movie)
	if err != nil || len(entries) != 1 || entries[0].release.Title != rawSearchReleaseTitle {
		t.Fatalf("expired entry served: entries=%v err=%v", entries, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", calls.Load())
	}
	a.usenet.rawMu.Lock()
	until := a.usenet.rawCache[key].until
	a.usenet.rawMu.Unlock()
	if !until.After(time.Now()) {
		t.Fatalf("cached until %v is not in the future", until)
	}

	if _, err := a.usenet.sharedRawSearchEntries(t.Context(), movie); err != nil || calls.Load() != 1 {
		t.Fatalf("fresh entry was not served from cache: calls=%d err=%v", calls.Load(), err)
	}

	a.usenet.rawMu.Lock()
	cached := a.usenet.rawCache[key]
	cached.until = time.Now().Add(-time.Millisecond)
	a.usenet.rawCache[key] = cached
	a.usenet.rawMu.Unlock()
	if _, err := a.usenet.sharedRawSearchEntries(t.Context(), movie); err != nil || calls.Load() != 2 {
		t.Fatalf("expired entry was not refetched: calls=%d err=%v", calls.Load(), err)
	}
}

func TestRawSearchFailureIsNotCached(t *testing.T) {
	var calls atomic.Int32
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "offline", http.StatusServiceUnavailable)
	})
	key := movie.Kind + ":" + movie.stremioID()
	for attempt := int32(1); attempt <= 2; attempt++ {
		if _, err := a.usenet.sharedRawSearchEntries(t.Context(), movie); err == nil {
			t.Fatalf("attempt %d succeeded", attempt)
		}
		if calls.Load() != attempt {
			t.Fatalf("attempt %d: upstream calls = %d", attempt, calls.Load())
		}
		a.usenet.rawMu.Lock()
		_, cached := a.usenet.rawCache[key]
		pending := len(a.usenet.rawLoads)
		a.usenet.rawMu.Unlock()
		if cached || pending != 0 {
			t.Fatalf("attempt %d: cached=%v pending=%d", attempt, cached, pending)
		}
	}
}

func TestRawSearchCacheStaysBounded(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(fmt.Sprintf("expired=%v", expired), func(t *testing.T) {
			a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
				writeRawSearchRelease(w)
			})
			u := a.usenet
			now := time.Now()
			u.rawMu.Lock()
			u.rawCache = make(map[string]rawSearchEntry, rawSearchCacheLimit)
			for i := range rawSearchCacheLimit {
				until := now.Add(time.Hour + time.Duration(i)*time.Minute)
				if expired && i < 10 {
					until = now.Add(-time.Second)
				}
				u.rawCache[fmt.Sprintf("seed:%d", i)] = rawSearchEntry{until: until}
			}
			u.rawMu.Unlock()

			entries, err := u.sharedRawSearchEntries(t.Context(), movie)
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries=%d err=%v", len(entries), err)
			}
			want := rawSearchCacheLimit
			if expired {
				want -= 9
			}
			u.rawMu.Lock()
			defer u.rawMu.Unlock()
			if len(u.rawCache) != want {
				t.Fatalf("cache size %d, want %d", len(u.rawCache), want)
			}
			if _, ok := u.rawCache["seed:0"]; ok {
				t.Fatal("expired or earliest entry kept")
			}
			if _, ok := u.rawCache[movie.Kind+":"+movie.stremioID()]; !ok {
				t.Fatal("new entry not cached")
			}
		})
	}
}

func TestRawSearchInvalidationRejectsInFlightLoad(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		writeRawSearchRelease(w)
	})
	key := movie.Kind + ":" + movie.stremioID()
	done := make(chan error, 1)
	go func() {
		_, err := a.usenet.sharedRawSearchEntries(t.Context(), movie)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("search did not start")
	}
	a.usenet.invalidateRawRelease(rawSearchReleaseTitle)
	close(release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("search did not finish")
	}
	a.usenet.rawMu.Lock()
	_, cached := a.usenet.rawCache[key]
	pending := len(a.usenet.rawLoads)
	a.usenet.rawMu.Unlock()
	if cached || pending != 0 {
		t.Fatalf("invalidated release cached=%v pending=%d", cached, pending)
	}
}

func TestRawSearchCacheConcurrentAccess(t *testing.T) {
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(time.Millisecond)
		writeRawSearchRelease(w)
	})
	key := movie.Kind + ":" + movie.stremioID()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 5 {
				entries, err := a.usenet.sharedRawSearchEntries(t.Context(), movie)
				if err != nil || len(entries) != 1 {
					t.Errorf("entries=%d err=%v", len(entries), err)
					return
				}
			}
		})
	}
	for range 3 {
		wg.Go(func() {
			for range 10 {
				a.invalidateRelease(rawSearchReleaseTitle)
				a.usenet.invalidateRawSearches()
				a.usenet.dropRawSearch(key)
			}
		})
	}
	wg.Wait()
	a.usenet.rawMu.Lock()
	defer a.usenet.rawMu.Unlock()
	if len(a.usenet.rawCache) > rawSearchCacheLimit || len(a.usenet.rawLoads) != 0 {
		t.Fatalf("raw cache %d pending %d", len(a.usenet.rawCache), len(a.usenet.rawLoads))
	}
}

// A viewer who opens a title and leaves again cuts the search off. Someone
// else waiting for the same title must get their own answer, not the failure.
func TestRawSearchContinuesWhenTheSearchingViewerLeaves(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
		// The server only notices that a client left once it has read the body.
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			return
		}
		writeRawSearchRelease(w)
	})
	leaving, leave := context.WithCancel(t.Context())
	left := make(chan error, 1)
	go func() {
		_, err := a.usenet.sharedRawSearchEntries(leaving, movie)
		left <- err
	}()
	<-started
	type answer struct {
		entries []streamEntry
		err     error
	}
	const waiting = 3
	answers := make(chan answer, waiting)
	for range waiting {
		go func() {
			entries, err := a.usenet.sharedRawSearchEntries(t.Context(), movie)
			answers <- answer{entries, err}
		}()
	}
	time.Sleep(20 * time.Millisecond) // let them join the running search
	leave()
	if err := <-left; err == nil {
		t.Fatal("the viewer who left got an answer")
	}
	for range waiting {
		if got := <-answers; got.err != nil || len(got.entries) != 1 {
			t.Fatalf("waiting viewer: entries=%d err=%v", len(got.entries), got.err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("searches = %d, want the cut-off one and one shared by those waiting", calls.Load())
	}
}
