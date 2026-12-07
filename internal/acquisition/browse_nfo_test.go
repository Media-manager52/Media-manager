package acquisition

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
)

// omgwtfnzbs search answers name no NFO, yet its getnfo lists audio and
// subtitle languages. The stream list must not wait for it: the first open
// returns the release as it is and one background request fills the cache.
func TestBackgroundNFOFetchesOnceAndNeverDelaysTheAnswer(t *testing.T) {
	nfo, err := os.ReadFile("../adapters/newznab/testdata/omgwtfnzbs_getnfo.html")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var requests []string
	release := make(chan struct{})
	transport := oldBoysPageTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests = append(requests, r.URL.Query().Get("t")+" "+r.URL.Query().Get("id")+" raw="+r.URL.Query().Get("raw"))
		mu.Unlock()
		<-release
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html"}}, Body: io.NopCloser(strings.NewReader(string(nfo))), Request: r}, nil
	})
	scheduler := indexers.NewScheduler(1, nil)
	id := uuid.NewV7()
	// The provider's search request has just used its pacing slot.
	if err := scheduler.Configure(id.String(), indexers.Budget{MinimumInterval: 300 * time.Millisecond, FailureBackoff: time.Second, MaximumBackoff: time.Minute, QueryLimit: 100, GrabLimit: 10, LimitWindow: time.Hour}); err != nil {
		t.Fatal(err)
	}
	client, err := newznab.New(newznab.Config{IndexerID: id.String(), BaseURL: "https://api.omgwtfnzbs.org/api", APIKey: "key", Timeout: time.Second}, scheduler, transport)
	if err != nil {
		t.Fatal(err)
	}
	if permit, err := scheduler.Acquire(context.Background(), id.String(), indexers.WorkloadInteractive); err != nil {
		t.Fatal(err)
	} else if err := permit.Record(context.Background(), indexers.OutcomeSuccess, nil); err != nil {
		t.Fatal(err)
	}
	if !client.FetchesNFOInBackground() {
		t.Fatal("omgwtfnzbs NFO is fetched in the background")
	}
	observation := releases.Observation{NativeGUID: "KYqXlQ", Title: "The.Bastard.Son.and.The.Devil.Himself.S01.GERMAN.DL.2160p.DV.HDR.WEB.H265-FX",
		Fields: []releases.RawField{{Name: "language", Value: "German"}}}
	service := &BrowseService{}
	started := time.Now()
	first := service.backgroundNFO(client, id.String(), observation)
	if time.Since(started) > 500*time.Millisecond || hasProviderSubtitles(first) {
		t.Fatal("the first open must return the release unchanged without waiting")
	}
	// A second open while the request runs starts no second request.
	service.backgroundNFO(client, id.String(), observation)
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	var later releases.Observation
	for time.Now().Before(deadline) {
		later = service.backgroundNFO(client, id.String(), observation)
		if hasProviderSubtitles(later) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 || requests[0] != "getnfo KYqXlQ raw=1" {
		t.Fatalf("requests=%q", requests)
	}
	facts := map[string][]string{}
	for _, f := range later.Facts {
		facts[f.Name] = f.Values
	}
	if strings.Join(facts["audio_languages"], ",") != "de,en" || !strings.Contains(strings.Join(facts["subtitle_languages"], ","), "en") {
		t.Fatalf("facts after NFO: %v", facts)
	}
	if len(observation.Fields) != 1 {
		t.Fatal("the caller's release must not change")
	}
}
