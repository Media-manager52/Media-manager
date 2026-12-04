package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// After the first read, a stale library is answered at once and replaced in
// the background, so a viewer never waits for the seconds-long read again.
func TestStaleLibraryIsAnsweredWhileItRefreshes(t *testing.T) {
	var reads atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		read := reads.Add(1)
		if read > 1 {
			<-release
		}
		title := "first"
		if read > 1 {
			title = "second"
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{"data": []map[string]any{{"id": "m1", "kind": "movie", "title": title, "identities": []map[string]string{{"namespace": "imdb", "value": "tt1", "state": "verified"}}}}})
	}))
	defer server.Close()
	mm := newMediaManager(server.URL, "token", server.Client())
	mm.ttl = time.Millisecond
	first, err := mm.Library(context.Background())
	if err != nil || first.byIMDb["tt1"].Title != "first" {
		t.Fatalf("first read = %+v, %v", first, err)
	}
	time.Sleep(5 * time.Millisecond)
	started := time.Now()
	stale, err := mm.Library(context.Background())
	if err != nil || stale != first || time.Since(started) > 100*time.Millisecond {
		t.Fatalf("stale read waited %s or changed: %v", time.Since(started), err)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		current, _ := mm.Library(context.Background())
		if current.byIMDb["tt1"].Title == "second" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background refresh never replaced the stale index")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
