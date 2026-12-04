package stremio

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSourceSamplesDoNotDelayPlaybackOrRepeatForSeeks(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		close(started)
		<-release
		_, _ = w.Write([]byte(`{"data":{"status":"sampled","samples":3}}`))
	}))
	defer mm.Close()
	a := newAddon(config{SourceProbe: true}, newMediaManager(mm.URL, "player", mm.Client()), cinemeta{})
	r := httptest.NewRequest("GET", "/play", nil)
	a.sampleSource(httptest.NewRequest("HEAD", "/play", nil), "/nuvio/file.mkv")
	returned := make(chan struct{})
	go func() { a.sampleSource(r, "/nuvio/file.mkv"); close(returned) }()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("sample delayed playback")
	}
	<-started
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() { defer wg.Done(); a.sampleSource(r, "/nuvio/file.mkv") }()
	}
	wg.Wait()
	close(release)
	a.probes.mu.Lock()
	entry := a.probes.entries["/nuvio/file.mkv"]
	a.probes.mu.Unlock()
	<-entry.done
	a.sampleSource(r, "/nuvio/file.mkv")
	if calls.Load() != 1 || entry.result.Status != "sampled" {
		t.Fatalf("calls=%d result=%+v", calls.Load(), entry.result)
	}
}
