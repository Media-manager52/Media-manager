package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFallbackRequiresExactEpisodeYearAndAudio(t *testing.T) {
	selected := choiceInfo{target: target{Kind: "series", IMDb: "tt7631058", Season: 1, Episode: 4}, year: 2022, indexer: "A", title: "Rings.S01.1080p", danishAudio: true}
	for _, mode := range []string{"other_episode", "other_season", "other_title", "other_year", "missing_year", "missing_audio", "same_provider", "different_release", "exact"} {
		t.Run(mode, func(t *testing.T) {
			a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
			candidate := selected
			candidate.indexer = "B"
			switch mode {
			case "other_episode":
				candidate.target.Episode = 5
			case "other_season":
				candidate.target.Season = 2
			case "other_title":
				candidate.target.IMDb = "tt1"
			case "other_year":
				candidate.year = 2023
			case "missing_year":
				candidate.year = 0
			case "missing_audio":
				candidate.danishAudio = false
			case "same_provider":
				candidate.indexer = "A"
			case "different_release":
				candidate.title = "Rings.S01.720p"
			}
			a.usenet.choices[choiceID] = selected
			a.usenet.choices["22222222-2222-4222-8222-222222222222"] = candidate
			_, _, ok := a.usenet.alternateChoice(choiceID, false)
			if ok != (mode == "exact") {
				t.Fatalf("fallback accepted=%v", ok)
			}
		})
	}
}

func TestFallbackMakesOnlyOneAdditionalAttemptAndPersistsBinding(t *testing.T) {
	for _, mode := range []string{"success", "all_fail", "timeout", "unconfigured"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			other := "22222222-2222-4222-8222-222222222222"
			mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if strings.Contains(r.URL.Path, choiceID) || mode != "success" {
					code, status := "streaming_retrieval_unavailable", 503
					if mode == "timeout" {
						code, status = "streaming_preparation_timeout", 504
					}
					if mode == "unconfigured" {
						code = "streaming_preparation_unavailable"
					}
					w.WriteHeader(status)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code}})
					return
				}
				_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/Rings.S01/file.mkv"}}`))
			}))
			defer mm.Close()
			root := t.TempDir()
			_ = os.MkdirAll(filepath.Join(root, "nuvio", "Rings.S01"), 0755)
			_ = os.WriteFile(filepath.Join(root, "nuvio", "Rings.S01", "file.mkv"), []byte("0123456789"), 0644)
			cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken}
			makeAddon := func() *addon { return newAddon(cfg, nil, cinemeta{}) }
			a := makeAddon()
			selected := choiceInfo{target: target{Kind: "series", IMDb: "tt7631058", Season: 1, Episode: 4}, year: 2022, indexer: "A", title: "Rings.S01.1080p"}
			a.usenet.choices[choiceID] = selected
			selected.indexer = "B"
			a.usenet.choices[other] = selected
			selected.indexer = "C"
			a.usenet.choices["33333333-3333-4333-8333-333333333333"] = selected
			request := func(a *addon) *httptest.ResponseRecorder {
				r := httptest.NewRequest("GET", "/"+testToken+"/usenet/"+choiceID, nil)
				r.Header.Set("Range", "bytes=2-4")
				w := httptest.NewRecorder()
				a.routes().ServeHTTP(w, r)
				return w
			}
			w := request(a)
			want := int32(1)
			if mode == "success" || mode == "all_fail" {
				want = 2
			}
			if calls.Load() != want {
				t.Fatalf("preparations=%d want=%d", calls.Load(), want)
			}
			if mode == "success" && (w.Code != 206 || w.Body.String() != "234") {
				t.Fatalf("response=%d %s", w.Code, w.Body)
			}
			// Repeated requests, including a restart, cannot trigger provider C.
			request(a)
			a = makeAddon()
			request(a)
			if calls.Load() != want {
				t.Fatalf("retry/restart made extra preparations=%d want=%d", calls.Load(), want)
			}
			if mode == "success" {
				info := a.usenet.choice(choiceID)
				if info.indexer != "B" || info.target.Episode != 4 || info.year != 2022 {
					t.Fatalf("lost actual fallback binding: %+v", info)
				}
			}
		})
	}
}

func TestSearchShowsEachFileOnceAndKeepsOtherCopies(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	releases := []usenetRelease{
		{ID: choiceID, Title: "The.Matrix.1999.1080p.WEB-DL", Indexer: "OldBoys", Facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}},
		{ID: "22222222-2222-4222-8222-222222222222", Title: "The.Matrix.1999.1080p.WEB-DL", Indexer: "Other indexer"},
	}
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: releases, Providers: []sourceProvider{{Name: "OldBoys", State: "complete"}, {Name: "Other indexer", State: "complete"}, {Name: "Empty", State: "complete"}, {Name: "Limited", State: "budget_exhausted"}}}})
	}))
	defer mm.Close()
	a.cfg.UsenetEnabled = true
	a.cfg.UsenetStateDir = t.TempDir()
	a.mm = newMediaManager(mm.URL, "owner", mm.Client())
	a.usenet = newUsenet(a)
	streams, err := a.usenet.search(context.Background(), target{Kind: "movie", IMDb: "tt0133093"})
	// One card for the file: the copy with Danish subtitle evidence. The
	// other indexer's copy stays registered as its playback fallback.
	if err != nil || len(streams) != 1 {
		t.Fatalf("streams=%d err=%v", len(streams), err)
	}
	if !strings.HasSuffix(streams[0]["url"].(string), "/usenet/"+choiceID) || !strings.Contains(streams[0]["title"].(string), "Danske undertekster") {
		t.Fatalf("card: %v", streams[0])
	}
	if info := a.usenet.choice("22222222-2222-4222-8222-222222222222"); info.indexer != "Other indexer" || danishSubtitleEvidence(info.evidence) {
		t.Fatalf("other copy not kept with its own evidence: %+v", info)
	}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/sources", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "kvote er opbrugt") || !strings.Contains(w.Body.String(), "Empty") {
		t.Fatalf("missing provider diagnostics: %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/wrong/sources", nil))
	if w.Code == 200 {
		t.Fatal("source status exposed without profile token")
	}
}
