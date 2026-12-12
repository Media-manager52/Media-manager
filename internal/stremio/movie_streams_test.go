package stremio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func readyTestAddon(t *testing.T, search http.HandlerFunc) (*addon, target) {
	t.Helper()
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			mm.handler(t).ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/streaming/search" {
			search(w, r)
			return
		}
		t.Error("unexpected request during listing")
		http.Error(w, "unexpected", 500)
	}))
	t.Cleanup(upstream.Close)
	a.cfg.ReadyFirst, a.cfg.UsenetEnabled = true, true
	a.cfg.UsenetStateDir = t.TempDir()
	a.cfg.MMBaseURL = upstream.URL
	a.mm.base = upstream.URL
	a.usenet = newUsenet(a)
	return a, target{Kind: "movie", IMDb: "tt0133093"}
}

func TestMoviePreviewSharesOneSearchAndKeepsAlternatives(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	a, movie := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-release
		fmt.Fprintf(w, `{"data":{"releases":[{"id":%q,"title":"Alternative.2020.2160p.WEB-DL","indexer":"Other"}]}}`, choiceID)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	replies := make(chan bool, 4)
	for range 4 {
		go func() {
			cards, err := a.streamsFor(ctx, movie)
			replies <- err == nil && len(cards) == 1 && strings.Contains(cards[0]["url"].(string), "/play/")
		}()
	}
	for range 4 {
		if !<-replies {
			t.Fatal("ready movie delayed or lost")
		}
	}
	cancel() // original HTTP clients have gone away
	unblock()
	waitFor(t, func() bool { a.streamsMu.Lock(); defer a.streamsMu.Unlock(); return len(a.streamLoads) == 0 })
	cards, err := a.streamsFor(t.Context(), movie)
	if err != nil || len(cards) != 2 || !strings.Contains(cards[1]["url"].(string), "/usenet/") || calls.Load() != 1 {
		t.Fatalf("cards=%d calls=%d err=%v", len(cards), calls.Load(), err)
	}
}

func TestMovieSearchLifetime(t *testing.T) {
	for _, tc := range []struct {
		state string
		ttl   time.Duration
	}{
		{"failed", 30 * time.Second}, {"deferred", 30 * time.Second}, {"unavailable", 90 * time.Second}, {"budget_exhausted", 5 * time.Minute}, {"complete", 5 * time.Minute},
	} {
		t.Run(tc.state, func(t *testing.T) {
			a, movie := readyTestAddon(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.state == "failed" {
					http.Error(w, "offline", http.StatusServiceUnavailable)
					return
				}
				fmt.Fprintf(w, `{"data":{"releases":[],"providers":[{"name":"Fixture","state":%q}]}}`, tc.state)
			})
			cards, err := a.streamsFor(t.Context(), movie)
			if err != nil || len(cards) == 0 {
				t.Fatal("missing movie", err)
			}
			a.streamsMu.Lock()
			defer a.streamsMu.Unlock()
			left := time.Until(a.streamsCache["movie:"+movie.stremioID()].until)
			if left > tc.ttl || left < tc.ttl-time.Second {
				t.Fatalf("lifetime %s, expected %s", left, tc.ttl)
			}
		})
	}
}

func TestKidsPreviewRequiresMeasuredSpeech(t *testing.T) {
	a := newAddon(config{KidsMode: true, ReadyFirst: true}, nil, cinemeta{})
	files := []managedFile{
		{DestinationRelative: "DANISH.mkv"},
		{DestinationRelative: "Subs.mkv", QualityEvidence: &fileQualityEvidence{Facts: qualityFacts{SubtitleLanguages: []string{"dan"}}}},
	}
	if len(a.readyPreview(t.Context(), target{Kind: "movie"}, files)) != 0 {
		t.Fatal("unconfirmed speech")
	}
	files = append(files, managedFile{DestinationRelative: "Audio.mkv", QualityEvidence: &fileQualityEvidence{Facts: qualityFacts{AudioLanguages: []string{"dan"}}}})
	cards := a.readyPreview(t.Context(), target{Kind: "movie"}, files)
	if len(cards) != 1 || streamReleaseKey(cards[0]) != normalizeReleaseTitle("Audio") {
		t.Fatal("expected only the measured file")
	}
}
