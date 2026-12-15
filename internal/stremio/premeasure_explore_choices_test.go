package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPremeasureSearchSpacingPreventsConcurrentCollisions(t *testing.T) {
	t.Cleanup(setPremeasureSearchGap(60 * time.Millisecond))
	var mu sync.Mutex
	var starts, ends []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/streaming/search" {
			start := time.Now()
			time.Sleep(70 * time.Millisecond) // longer than gap, like a two-step series search
			end := time.Now()
			mu.Lock()
			starts = append(starts, start)
			ends = append(ends, end)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
				"providers": []map[string]any{{"name": "NZBgeek", "state": "complete"}},
				"releases":  []any{},
			}})
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	makeAddon := func(imdb string) *addon {
		snap := filepath.Join(t.TempDir(), "snapshot.json")
		body, _ := json.Marshal(map[string]any{"catalogs": map[string]any{
			"row": []map[string]any{{"id": imdb, "type": "movie", "name": "Film " + imdb, "releaseInfo": "2024"}},
		}})
		if err := os.WriteFile(snap, body, 0o644); err != nil {
			t.Fatal(err)
		}
		cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), MMBaseURL: server.URL, MMOwnerToken: "owner", AddonToken: testToken, CatalogSnapshot: snap}
		return newAddon(cfg, newMediaManager(server.URL, "owner", server.Client()), cinemeta{})
	}
	a1 := makeAddon("tt0000011")
	a2 := makeAddon("tt0000012")

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := a1.usenet.premeasureSearch(t.Context(), target{Kind: "movie", IMDb: "tt0000011"}); err != nil {
			t.Errorf("search 1: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := a2.usenet.premeasureSearch(t.Context(), target{Kind: "movie", IMDb: "tt0000012"}); err != nil {
			t.Errorf("search 2: %v", err)
		}
	}()
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 2 {
		t.Fatalf("expected 2 searches, got %d", len(starts))
	}
	if gapAfterFinish := starts[1].Sub(ends[0]); gapAfterFinish < 45*time.Millisecond {
		t.Fatalf("second premeasure search did not wait after first finished: start2-end1=%v, want >= 45ms", gapAfterFinish)
	}

	// Incomplete searches (slow providers still running in the background) double
	// the post-search cooldown before the next worker starts.
	setPremeasureSearchGap(60 * time.Millisecond)
	_, err := runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		time.Sleep(premeasureCacheSkip + 5*time.Millisecond)
		return nil, true, nil
	})
	if err != nil {
		t.Fatalf("incomplete paced search: %v", err)
	}
	afterIncomplete := time.Now()
	_, err = runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		return nil, false, nil
	})
	if err != nil {
		t.Fatalf("follow-up paced search: %v", err)
	}
	if waited := time.Since(afterIncomplete); waited < 95*time.Millisecond {
		t.Fatalf("expected doubled cooldown after incomplete search, waited %v (want >= 95ms)", waited)
	}

	// Context cancellation stops waiting promptly instead of blocking for the gap.
	setPremeasureSearchGap(5 * time.Second)
	_, _ = runPacedPremeasureSearch(t.Context(), func() ([]streamEntry, bool, error) {
		time.Sleep(premeasureCacheSkip + 5*time.Millisecond)
		return nil, false, nil
	})
	cancelCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runPacedPremeasureSearch(cancelCtx, func() ([]streamEntry, bool, error) {
		t.Fatal("cancelled premeasure search should not run")
		return nil, false, nil
	}); err == nil {
		t.Fatal("expected cancelled context to abort premeasure search wait")
	}
}

const (
	idUHD    = "5e1d8a64-0000-4000-8000-000000000101"
	idWeb    = "5e1d8a64-0000-4000-8000-000000000102"
	idBluRay = "5e1d8a64-0000-4000-8000-000000000103"
)

func TestPremeasureExploresOneLikelyUploadWithoutADanishHint(t *testing.T) {
	releases := []usenetRelease{
		{ID: idUHD, Title: "Film.2019.2160p.BluRay.REMUX-U", Indexer: "One"},
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	// Danish speech, although no name says so (like a Nordic Blu-ray).
	m := &premeasureMM{releases: releases, audio: map[string][]string{idBluRay: {"da", "en"}, idWeb: {"en"}, idUHD: {"en"}}}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(1)
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureCovered || len(result.Attempts) != 1 || !result.Attempts[0].Explored || result.Attempts[0].Release != releases[2].Title {
		t.Fatalf("Blu-ray 1080p not explored first: %+v", result)
	}
	if a.usenet.exploreLeft.Load() != 0 {
		t.Fatal("budget not used")
	}
}

func TestPremeasureExploresAtMostOneUploadPerFilmAndOnlyWithinBudget(t *testing.T) {
	releases := []usenetRelease{
		{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"},
		{ID: idBluRay, Title: "Film.2019.1080p.BluRay.x264-B", Indexer: "Two"},
	}
	m := &premeasureMM{releases: releases, audio: map[string][]string{idBluRay: {"en"}, idWeb: {"da"}}}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(5)
	result := a.premeasureOne(context.Background(), a.premeasureFilms()[0])
	if result.Outcome != premeasureMissing || len(result.Attempts) != 1 || !strings.Contains(result.Reason, "den mest sandsynlige blev målt: 1 uden dansk tale") {
		t.Fatalf("result = %+v", result)
	}
	if a.usenet.exploreLeft.Load() != 4 {
		t.Fatalf("budget = %d", a.usenet.exploreLeft.Load())
	}
	// Without budget nothing is measured.
	b := newPremeasureAddon(t, &premeasureMM{releases: releases[:1], audio: map[string][]string{idWeb: {"da"}}}, "en")
	if result := b.premeasureOne(context.Background(), b.premeasureFilms()[0]); len(result.Attempts) != 0 || !strings.Contains(result.Reason, "tyder på dansk tale (hverken navn eller indexer)") {
		t.Fatalf("explored without budget: %+v", result)
	}
}

func TestExploreRankSkipsKindsThatRarelyHaveDanishSpeech(t *testing.T) {
	for title, want := range map[string]bool{
		"Film.2019.2160p.WEB-DL-U":        false,
		"Film.2019.1080p.DV.WEB-DL-D":     false,
		"Film.2019.1080p.Retail.WEB-DL-R": true,
		"Film.2019.720p.HDTV-H":           true,
	} {
		if _, ok := exploreRank(usenetRelease{Title: title}, nil); ok != want {
			t.Errorf("%s: %v", title, ok)
		}
	}
	retail, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.Retail.WEB-DL-R"}, nil)
	bluray, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.BluRay.x264-B"}, nil)
	if !lessKey(retail[:], bluray[:]) {
		t.Error("retail is not tried before Blu-ray")
	}
}

func TestExplorePrefersReleaseGroupsWithMeasuredDanishAudio(t *testing.T) {
	groups := map[string]bool{"good": true}
	good, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Good"}, groups)
	plain, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.WEB-DL-Plain"}, groups)
	retail, _ := exploreRank(usenetRelease{Title: "Film.2019.1080p.Retail.WEB-DL-Plain"}, groups)
	if !lessKey(good[:], plain[:]) {
		t.Error("a group with measured Danish audio is not tried before an equally ranked other")
	}
	if !lessKey(retail[:], good[:]) {
		t.Error("a good group jumped ahead of a better-ranked kind")
	}
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	entries := []streamEntry{
		{release: usenetRelease{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-Plain", Indexer: "One"}},
		{release: usenetRelease{ID: idBluRay, Title: "Film.2019.1080p.WEB-DL-Good", Indexer: "Two"}},
	}
	film := target{Kind: "movie", IMDb: "tt0000001"}
	if next, ok := a.usenet.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idWeb {
		t.Fatalf("without group stats picked %+v ok=%v, want the first upload", next, ok)
	}
	a.usenet.exploreGroups = groups
	if next, ok := a.usenet.pickExploreCandidate(film, entries, map[string]bool{}); !ok || next.id != idBluRay {
		t.Fatalf("with group stats picked %+v ok=%v, want the measured group", next, ok)
	}
}
