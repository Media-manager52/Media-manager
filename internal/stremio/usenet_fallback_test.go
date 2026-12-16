package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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

func TestTryFallbackSkipsDegradedPreparedRelease(t *testing.T) {
	dir := t.TempDir()
	mount := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mount, "nuvio", "degraded"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mount, "nuvio", "healthy"), 0o755); err != nil {
		t.Fatal(err)
	}
	degradedPath := "/nuvio/degraded/ep.mkv"
	healthyPath := "/nuvio/healthy/ep.mkv"
	for _, rel := range []string{"nuvio/degraded/ep.mkv", "nuvio/healthy/ep.mkv"} {
		if err := os.WriteFile(filepath.Join(mount, rel), []byte("video"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/streaming/health" {
			status := "healthy"
			if r.URL.Query().Get("path") == degradedPath {
				status = "degraded"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"status":"` + status + `"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer mm.Close()

	a := newAddon(config{
		AddonToken:     testToken,
		PublicBaseURL:  "https://stremio.example.test",
		UsenetEnabled:  true,
		UsenetStateDir: dir,
		AltMountRoot:   mount,
	}, newMediaManager(mm.URL, "player", mm.Client()), cinemeta{})

	tgt := target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}
	failedID := "11111111-1111-4111-8111-111111111111"
	degradedID := "22222222-2222-4222-8222-222222222222"
	healthyID := "33333333-3333-4333-8333-333333333333"
	a.usenet.mu.Lock()
	a.usenet.choices[failedID] = choiceInfo{indexer: "IdxA", title: "Show.S01E01.2160p-Dead", evidence: "Indexer reported", healthKey: "k-dead", year: 2022, target: tgt, size: 2_000_000_000}
	a.usenet.choices[degradedID] = choiceInfo{indexer: "IdxB", title: "Show.S01E01.2160p-Degraded", evidence: "Indexer reported", healthKey: "k-degraded", year: 2022, target: tgt, size: 1_000_000_000}
	a.usenet.choices[healthyID] = choiceInfo{indexer: "IdxC", title: "Show.S01E01.2160p-Healthy", evidence: "Indexer reported", healthKey: "k-healthy", year: 2022, target: tgt, size: 4_000_000_000}
	a.usenet.preparedTitles[normalizeReleaseTitle("Show.S01E01.2160p-Degraded")] = degradedPath
	a.usenet.preparedTitles[normalizeReleaseTitle("Show.S01E01.2160p-Healthy")] = healthyPath
	a.usenet.mu.Unlock()

	raw, info, ok := a.usenet.tryFallback(context.Background(), failedID, errDeadRelease)
	if !ok || raw != healthyPath || info.title != "Show.S01E01.2160p-Healthy" {
		t.Fatalf("tryFallback = (%q, %+v, %v), want healthy release %q", raw, info, ok, healthyPath)
	}
	if _, stillReady := a.usenet.preparedFor("Show.S01E01.2160p-Degraded"); stillReady {
		t.Fatal("degraded release must be evicted from preparedTitles")
	}
	if !a.usenet.isBlocked("k-degraded") {
		t.Fatal("degraded release must be blocked from reuse")
	}
}

func TestUsenetPlayEvictsDegradedReusedReleaseOnStartRangeOnly(t *testing.T) {
	mount := t.TempDir()
	for _, rel := range []string{"nuvio/degraded/ep.mkv", "nuvio/healthy/ep.mkv"} {
		full := filepath.Join(mount, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mount, "nuvio/degraded/ep.mkv"), []byte("DEGRADED00"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mount, "nuvio/healthy/ep.mkv"), []byte("HEALTHY111"), 0o600); err != nil {
		t.Fatal(err)
	}
	degradedPath := "/nuvio/degraded/ep.mkv"
	healthyPath := "/nuvio/healthy/ep.mkv"
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/streaming/health":
			status := "healthy"
			if r.URL.Query().Get("path") == degradedPath {
				status = "degraded"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"status":"` + status + `"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v1/streaming/releases/") && strings.HasSuffix(r.URL.Path, "/prepare"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"path":"` + healthyPath + `"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mm.Close()

	newTestCase := func() (*addon, string, string) {
		a := newAddon(config{
			AddonToken:     testToken,
			PublicBaseURL:  "https://stremio.example.test",
			MMBaseURL:      mm.URL,
			MMOwnerToken:   "owner",
			UsenetEnabled:  true,
			UsenetStateDir: t.TempDir(),
			AltMountRoot:   mount,
		}, newMediaManager(mm.URL, "player", mm.Client()), cinemeta{})
		tgt := target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}
		degradedID := "22222222-2222-4222-8222-222222222222"
		altID := "33333333-3333-4333-8333-333333333333"
		a.usenet.mu.Lock()
		a.usenet.choices[degradedID] = choiceInfo{indexer: "IdxA", title: "Show.S01E01.2160p-Degraded", evidence: "Indexer reported", healthKey: "k-degraded", year: 2022, target: tgt, rank: 1}
		a.usenet.choices[altID] = choiceInfo{indexer: "IdxB", title: "Show.S01E01.2160p-Degraded", evidence: "Indexer reported", healthKey: "k-alt", year: 2022, target: tgt, rank: 2}
		a.usenet.preparedTitles[normalizeReleaseTitle("Show.S01E01.2160p-Degraded")] = degradedPath
		a.usenet.mu.Unlock()
		return a, degradedID, altID
	}

	// Opening at byte 0 evicts the degraded file and serves the healthy fallback.
	a, degradedID, _ := newTestCase()
	req := httptest.NewRequest("GET", "/"+testToken+"/usenet/"+degradedID, nil)
	req.Header.Set("Range", "bytes=0-6")
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "HEALTHY" {
		t.Fatalf("start range response = %d %q, want 206 HEALTHY", rec.Code, rec.Body.String())
	}
	if !a.usenet.isBlocked("k-degraded") {
		t.Fatal("degraded release must be blocked after start-range eviction")
	}

	// A mid-stream seek on an already-open stream does not swap files mid-demux.
	a2, degradedID2, _ := newTestCase()
	seekReq := httptest.NewRequest("GET", "/"+testToken+"/usenet/"+degradedID2, nil)
	seekReq.Header.Set("Range", "bytes=2-5")
	seekRec := httptest.NewRecorder()
	a2.routes().ServeHTTP(seekRec, seekReq)
	if seekRec.Code != http.StatusPartialContent || seekRec.Body.String() != "GRAD" {
		t.Fatalf("mid-stream seek response = %d %q, want 206 GRAD from open file", seekRec.Code, seekRec.Body.String())
	}
}

func TestSearchSkipsAndEvictsDegradedPreparedFileAndFallbackDropsSiblingRecord(t *testing.T) {
	mount := t.TempDir()
	for _, rel := range []string{"nuvio/degraded/ep.mkv", "nuvio/healthy/ep.mkv"} {
		full := filepath.Join(mount, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(mount, "nuvio/degraded/ep.mkv"), []byte("BROKEN0000"), 0o600)
	_ = os.WriteFile(filepath.Join(mount, "nuvio/healthy/ep.mkv"), []byte("HEALTHY123"), 0o600)
	degradedPath := "/nuvio/degraded/ep.mkv"
	healthyPath := "/nuvio/healthy/ep.mkv"

	idA := "11111111-1111-4111-8111-111111111111"
	idB := "22222222-2222-4222-8222-222222222222"
	var prepareCalls atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/streaming/health":
			status := "healthy"
			if r.URL.Query().Get("path") == degradedPath {
				status = "degraded"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"status": status}})
		case r.URL.Path == "/api/v1/streaming/search":
			_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{
				Releases: []usenetRelease{
					{ID: idA, Title: "Tulsa.King.S04E09.2160p.DUAL-BiOMA", Indexer: "DrunkenSlug {DK}", Facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}},
					{ID: idB, Title: "Tulsa.King.S04E09.2160p.DUAL-BiOMA", Indexer: "altHUB {DK}", Facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}},
				},
			}})
		case strings.HasPrefix(r.URL.Path, "/api/v1/streaming/releases/") && strings.HasSuffix(r.URL.Path, "/prepare"):
			prepareCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"path": healthyPath}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mm.Close()

	// Part 1: search must detect the degraded prepared file on disk, evict it,
	// and never persist ready choice files pointing at the broken file.
	stateDir := t.TempDir()
	a := newAddon(config{
		AddonToken:     testToken,
		PublicBaseURL:  "https://stremio.example.test",
		MMBaseURL:      mm.URL,
		MMOwnerToken:   "owner",
		UsenetEnabled:  true,
		UsenetStateDir: stateDir,
		AltMountRoot:   mount,
	}, newMediaManager(mm.URL, "player", mm.Client()), cinemeta{})
	a.snapshot.Store(&catalogSnapshot{byID: map[string]catalogSnapshotItem{
		"tt16358384": {ID: "tt16358384", Type: "series", Name: "Tulsa King", ReleaseInfo: "2022"},
	}})
	a.usenet.rememberPrepared(degradedPath, "Tulsa.King.S04E09.2160p.DUAL-BiOMA")
	streams, err := a.usenet.search(context.Background(), target{Kind: "series", IMDb: "tt16358384", Season: 4, Episode: 9})
	if err != nil || len(streams) == 0 {
		t.Fatalf("search err=%v streams=%d", err, len(streams))
	}
	if _, stillReady := a.usenet.preparedFor("Tulsa.King.S04E09.2160p.DUAL-BiOMA"); stillReady {
		t.Fatal("search left degraded prepared file in preparedTitles")
	}
	if _, err := os.Stat(filepath.Join(stateDir, idB+".json")); !os.IsNotExist(err) {
		t.Fatalf("search persisted degraded ready file onto sibling choice %s", idB)
	}

	// Part 2: even if both sibling choices ALREADY had persisted ready files
	// pointing at a file that later becomes degraded, evicting choice A drops
	// choice B's stale record so fallback prepares B fresh instead of replaying
	// the evicted degraded file in a 503 loop.
	stateDir2 := t.TempDir()
	a2 := newAddon(config{
		AddonToken:     testToken,
		PublicBaseURL:  "https://stremio.example.test",
		MMBaseURL:      mm.URL,
		MMOwnerToken:   "owner",
		UsenetEnabled:  true,
		UsenetStateDir: stateDir2,
		AltMountRoot:   mount,
	}, newMediaManager(mm.URL, "player", mm.Client()), cinemeta{})
	tgt := target{Kind: "series", IMDb: "tt16358384", Season: 4, Episode: 9}
	infoA := choiceInfo{indexer: "DrunkenSlug {DK}", title: "Tulsa.King.S04E09.2160p.DUAL-BiOMA", evidence: "Indexer reported", healthKey: "k-a", year: 2022, target: tgt, rank: 1}
	infoB := choiceInfo{indexer: "altHUB {DK}", title: "Tulsa.King.S04E09.2160p.DUAL-BiOMA", evidence: "Indexer reported", healthKey: "k-b", year: 2022, target: tgt, rank: 1}
	a2.usenet.mu.Lock()
	a2.usenet.choices[idA] = infoA
	a2.usenet.choices[idB] = infoB
	a2.usenet.preparedTitles[normalizeReleaseTitle(infoA.title)] = degradedPath
	a2.usenet.mu.Unlock()
	if err := a2.usenet.persistReadyChoice(idA, degradedPath, tgt, infoA); err != nil {
		t.Fatal(err)
	}
	if err := a2.usenet.persistReadyChoice(idB, degradedPath, tgt, infoB); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("GET", "/"+testToken+"/usenet/"+idA, nil)
	req.Header.Set("Range", "bytes=0-6")
	w := httptest.NewRecorder()
	a2.routes().ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent || w.Body.String() != "HEALTHY" {
		t.Fatalf("expected healthy fallback after evicting degraded sibling record, got status=%d body=%q", w.Code, w.Body.String())
	}
	if prepareCalls.Load() != 1 {
		t.Fatalf("expected sibling fallback to prepare fresh once, got %d calls", prepareCalls.Load())
	}
}

func TestReadyChoiceRefreshesChangedStoredMetadata(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	raw := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	tgt := target{Kind: "movie", IMDb: "tt0133093"}
	oldChoice := &storedChoiceInfo{
		Indexer: "OldIndexer", Release: "Release", Title: "Release", HealthKey: "old",
	}
	if err := writeJSONState(u.recordPath(id), &preparedStream{
		URL: raw, At: time.Now(), Target: &tgt, Choice: oldChoice,
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	info := choiceInfo{
		target: tgt, indexer: "NewIndexer", title: "Release", displayTitle: "Release",
		evidence: "Danish subtitles", healthKey: "new", danishAudio: true,
	}
	if err := u.persistReadyChoice(id, raw, tgt, info); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(disk, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Choice == nil || saved.Choice.Indexer != "NewIndexer" || saved.Choice.HealthKey != "new" || !saved.Choice.DanishAudio || saved.Choice.Evidence != "Danish subtitles" {
		t.Fatalf("durable choice after metadata refresh = %+v, want new metadata", saved.Choice)
	}
}

func TestMarkUnhealthyChoicePreservesFallbackReservation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	third := "33333333-3333-4333-8333-333333333333"
	raw := "/nuvio/ready/file.mkv"
	done := make(chan struct{})
	close(done)
	tgt := target{Kind: "movie", IMDb: "tt1234567"}
	u.streams[id] = &preparedStream{
		URL: raw, Target: &tgt, Choice: storeChoice(choiceInfo{target: tgt}),
		FallbackAttempt: other, FallbackConsumed: true, done: done,
	}
	u.markUnhealthyChoice(id, raw, choiceInfo{target: tgt, title: "Example", indexer: "A"})

	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || current.FallbackAttempt != other || !current.FallbackConsumed {
		t.Fatalf("record after unhealthy transition = %+v, want consumed fallback reservation %q", current, other)
	}
	rawRecord, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(rawRecord, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != other || !saved.FallbackConsumed || saved.Error == "" || !saved.FallbackSafe {
		t.Fatalf("durable record = %+v, want fallback-safe failure with consumed reservation", saved)
	}
	if reserved, existing := u.reserveFallback(context.Background(), id, third); reserved || existing != "" {
		t.Fatalf("reserveFallback after unhealthy transition = (%v, %q), want refusal after consumed fallback", reserved, existing)
	}
}

func TestReserveFallbackWaitsForPendingDurableWrite(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	third := "33333333-3333-4333-8333-333333333333"
	done := make(chan struct{})
	close(done)
	wait := make(chan struct{})
	u.streams[id] = &preparedStream{FallbackAttempt: other, FallbackSafe: true, done: done}
	u.fallbackPending = map[string]chan struct{}{id: wait}

	result := make(chan struct {
		reserved bool
		existing string
	}, 1)
	go func() {
		reserved, existing := u.reserveFallback(context.Background(), id, third)
		result <- struct {
			reserved bool
			existing string
		}{reserved, existing}
	}()
	select {
	case got := <-result:
		t.Fatalf("reserveFallback returned before the durable write settled: %+v", got)
	case <-time.After(40 * time.Millisecond):
	}
	u.mu.Lock()
	delete(u.fallbackPending, id)
	close(wait)
	u.mu.Unlock()
	select {
	case got := <-result:
		if got.reserved || got.existing != other {
			t.Fatalf("reserveFallback after pending write = %+v, want existing %q", got, other)
		}
	case <-time.After(time.Second):
		t.Fatal("reserveFallback remained blocked after durable write settled")
	}
}

func TestDropStalePreparedPreservesFallbackReservation(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	third := "33333333-3333-4333-8333-333333333333"
	done := make(chan struct{})
	close(done)
	p := &preparedStream{
		URL: "/nuvio/missing/movie.mkv", At: time.Now().Add(-time.Hour),
		FallbackAttempt: other, FallbackConsumed: true, done: done,
	}
	u.mu.Lock()
	u.streams[id] = p
	u.mu.Unlock()
	if err := u.dropStalePrepared(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || current.Error == "" || current.FallbackAttempt != other || !current.FallbackConsumed || !current.SkipBlock {
		t.Fatalf("record after stale eviction = %+v, want non-blocking failure preserving consumed fallback", current)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != other || !saved.FallbackConsumed || !saved.SkipBlock {
		t.Fatalf("durable record after stale eviction = %+v, want preserved non-blocking reservation", saved)
	}
	if reserved, existing := u.reserveFallback(context.Background(), id, third); reserved || existing != "" {
		t.Fatalf("reserveFallback after stale eviction = (%v, %q), want refusal", reserved, existing)
	}
}

func TestDropStalePreparedDiskRecordDoesNotRetainMemory(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	if err := writeJSONState(u.recordPath(id), &preparedStream{
		URL: "/nuvio/missing/movie.mkv", At: time.Now().Add(-time.Hour),
		FallbackAttempt: other, FallbackConsumed: true,
	}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := u.dropStalePrepared(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current != nil {
		t.Fatalf("disk-loaded stale record remained cached: %+v", current)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Error == "" || saved.FallbackAttempt != other || !saved.FallbackConsumed || !saved.FallbackSafe || !saved.SkipBlock {
		t.Fatalf("durable disk record after stale eviction = %+v, want safe non-blocking fallback failure", saved)
	}
}

func TestBindReadyChoiceConsumesReservationOnUnchangedPath(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	raw := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	tgt := target{Kind: "movie", IMDb: "tt0133093"}
	info := choiceInfo{target: tgt, title: "Release", indexer: "Indexer"}
	done := make(chan struct{})
	close(done)
	u.mu.Lock()
	u.streams[id] = &preparedStream{
		URL: raw, At: time.Now(), Target: &tgt, Choice: storeChoice(info),
		FallbackAttempt: other, done: done,
	}
	u.mu.Unlock()
	if err := u.bindReadyChoice(id, raw, info); err != nil {
		t.Fatal(err)
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || !current.FallbackConsumed {
		t.Fatalf("in-memory record after bind = %+v, want consumed reservation", current)
	}
	disk, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(disk, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.FallbackConsumed {
		t.Fatalf("durable record after bind = %+v, want consumed reservation", saved)
	}
}

func TestEvictPreparedSiblingPreservesFallbackReservation(t *testing.T) {
	stateDir := t.TempDir()
	mountDir := t.TempDir()
	raw := "/nuvio/ready/movie.mkv"
	mounted := filepath.Join(mountDir, "nuvio", "ready", "movie.mkv")
	if err := os.MkdirAll(filepath.Dir(mounted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mounted, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: stateDir, AltMountRoot: mountDir}, nil, cinemeta{})
	u := a.usenet
	keepID := "11111111-1111-4111-8111-111111111111"
	siblingID := "22222222-2222-4222-8222-222222222222"
	other := "33333333-3333-4333-8333-333333333333"
	done := make(chan struct{})
	close(done)
	u.mu.Lock()
	u.streams[keepID] = &preparedStream{URL: raw, At: time.Now(), done: done}
	u.streams[siblingID] = &preparedStream{
		URL: raw, At: time.Now(), FallbackAttempt: other, FallbackConsumed: true, done: done,
	}
	u.mu.Unlock()
	u.evictPreparedByPathExcept(raw, keepID)
	u.mu.Lock()
	sibling := u.streams[siblingID]
	u.mu.Unlock()
	if sibling == nil || sibling.Error == "" || sibling.FallbackAttempt != other || !sibling.FallbackConsumed {
		t.Fatalf("sibling after path eviction = %+v, want failure preserving reservation", sibling)
	}
	disk, err := os.ReadFile(u.recordPath(siblingID))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(disk, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != other || !saved.FallbackConsumed {
		t.Fatalf("durable sibling after path eviction = %+v, want preserved reservation", saved)
	}
}

func TestRecordBoundChoiceKeepsCommittedFallbackMetadata(t *testing.T) {
	u := &usenetService{choices: map[string]choiceInfo{}}
	id := "11111111-1111-4111-8111-111111111111"
	info := choiceInfo{title: "Fallback", indexer: "B", healthKey: "fallback-key"}
	err := u.recordBoundChoice(id, info, &committedWriteError{err: errors.New("dir sync")})
	if err == nil {
		t.Fatal("committed write error was not reported")
	}
	if got := u.choices[id]; got.title != info.title || got.indexer != info.indexer || got.healthKey != info.healthKey {
		t.Fatalf("bound choice metadata = %+v, want committed fallback identity %+v", got, info)
	}
	otherID := "22222222-2222-4222-8222-222222222222"
	if err := u.recordBoundChoice(otherID, info, errors.New("rename failed")); err == nil {
		t.Fatal("uncommitted write error was not reported")
	}
	if _, exists := u.choices[otherID]; exists {
		t.Fatal("uncommitted fallback write updated choice metadata")
	}
}

func TestFallbackReservationCommittedErrorStaysUnconfirmed(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	original := &preparedStream{URL: "/nuvio/ready/movie.mkv"}
	next := &preparedStream{URL: original.URL, FallbackAttempt: "other"}
	u := &usenetService{streams: map[string]*preparedStream{id: next}}
	u.mu.Lock()
	u.reconcileFallbackReservationWriteLocked(id, next, original, &committedWriteError{err: errors.New("dir sync")})
	kept := u.streams[id]
	unconfirmed := kept.FallbackUnconfirmed
	u.mu.Unlock()
	if kept != next || kept.FallbackAttempt != "other" || !unconfirmed {
		t.Fatalf("committed reservation = %+v, want retained unconfirmed fallback identity", kept)
	}
	u.mu.Lock()
	u.reconcileFallbackReservationWriteLocked(id, next, original, errors.New("rename failed"))
	rolledBack := u.streams[id]
	u.mu.Unlock()
	if rolledBack != original || rolledBack.FallbackAttempt != "" {
		t.Fatalf("uncommitted reservation = %+v, want original record", rolledBack)
	}
}

func TestFallbackReservationRetryConfirmsDurableRecord(t *testing.T) {
	dir := t.TempDir()
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	done := make(chan struct{})
	close(done)
	u := &usenetService{
		a: &addon{cfg: config{UsenetStateDir: dir}},
		streams: map[string]*preparedStream{id: {
			URL: "/nuvio/ready/movie.mkv", FallbackAttempt: other,
			FallbackUnconfirmed: true, done: done,
		}},
	}
	reserved, existing := u.reserveFallback(context.Background(), id, "another")
	if reserved || existing != other {
		t.Fatalf("confirmed retry = reserved:%v existing:%q, want existing reservation without new retrieval", reserved, existing)
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || current.FallbackAttempt != other || current.FallbackUnconfirmed {
		t.Fatalf("confirmed memory record = %+v", current)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.FallbackAttempt != other || saved.FallbackConsumed {
		t.Fatalf("durable confirmed record = %+v", saved)
	}
}

func TestConsumeFallbackRetriesFailedWrite(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.WriteFile(state, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	done := make(chan struct{})
	close(done)
	u := &usenetService{
		a:       &addon{cfg: config{UsenetStateDir: state}},
		streams: map[string]*preparedStream{id: {FallbackAttempt: other, done: done}},
	}
	u.consumeFallback(id, other)
	u.mu.Lock()
	consumed := u.streams[id].FallbackConsumed
	u.mu.Unlock()
	if !consumed {
		t.Fatal("in-memory record was not marked consumed before retry")
	}
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(filepath.Join(state, id+".json"))
		if err == nil {
			var saved preparedStream
			if json.Unmarshal(raw, &saved) == nil && saved.FallbackConsumed {
				time.Sleep(10 * time.Millisecond)
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("failed fallback consumption was not retained for retry: err=%v raw=%q", err, raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestConsumeFallbackRetryWaitsForUnfinishedReplacement(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.WriteFile(state, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	done := make(chan struct{})
	close(done)
	original := &preparedStream{URL: "/nuvio/ready/old.mkv", FallbackAttempt: other, done: done}
	u := &usenetService{
		a:       &addon{cfg: config{UsenetStateDir: state}},
		streams: map[string]*preparedStream{id: original},
	}
	u.consumeFallback(id, other)
	u.mu.Lock()
	consumedRecord := u.streams[id]
	u.mu.Unlock()
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	placeholder := &preparedStream{URL: "/nuvio/ready/new.mkv", done: make(chan struct{})}
	u.mu.Lock()
	u.streams[id] = placeholder
	u.mu.Unlock()
	time.Sleep(250 * time.Millisecond)
	if raw, err := os.ReadFile(filepath.Join(state, id+".json")); err == nil {
		t.Fatalf("retry persisted unfinished replacement: %s", raw)
	}
	u.mu.Lock()
	close(placeholder.done)
	u.streams[id] = consumedRecord
	u.mu.Unlock()
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(filepath.Join(state, id+".json"))
		if err == nil {
			var saved preparedStream
			if json.Unmarshal(raw, &saved) == nil {
				if saved.URL == placeholder.URL {
					t.Fatalf("rolled-back replacement reached disk: %+v", saved)
				}
				if saved.URL == original.URL && saved.FallbackConsumed {
					time.Sleep(10 * time.Millisecond)
					break
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("retried record was not written: err=%v raw=%s", err, raw)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReserveFallbackWaitsForPendingReadyReplacement(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	done := make(chan struct{})
	placeholder := &preparedStream{URL: "/nuvio/ready/movie.mkv", FallbackAttempt: other, FallbackUnconfirmed: true, done: done}
	u := &usenetService{
		a:       &addon{cfg: config{UsenetStateDir: t.TempDir()}},
		streams: map[string]*preparedStream{id: placeholder},
	}
	type result struct {
		reserved bool
		existing string
	}
	results := make(chan result, 1)
	go func() {
		reserved, existing := u.reserveFallback(context.Background(), id, "another")
		results <- result{reserved, existing}
	}()
	select {
	case got := <-results:
		t.Fatalf("reservation did not wait for pending replacement: %+v", got)
	case <-time.After(50 * time.Millisecond):
	}
	close(done)
	select {
	case got := <-results:
		if got.reserved || got.existing != other {
			t.Fatalf("reservation after replacement = %+v, want existing fallback", got)
		}
	case <-time.After(time.Second):
		t.Fatal("reservation still waiting after replacement completed")
	}
}

func TestConsumeFallbackWaitsForPendingReadyReplacement(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	other := "22222222-2222-4222-8222-222222222222"
	done := make(chan struct{})
	placeholder := &preparedStream{URL: "/nuvio/ready/new.mkv", FallbackAttempt: other, done: done}
	u := &usenetService{
		a:       &addon{cfg: config{UsenetStateDir: t.TempDir()}},
		streams: map[string]*preparedStream{id: placeholder},
	}
	finished := make(chan struct{})
	go func() {
		u.consumeFallback(id, other)
		close(finished)
	}()
	time.Sleep(50 * time.Millisecond)
	u.mu.Lock()
	consumedEarly := u.streams[id].FallbackConsumed
	u.mu.Unlock()
	if consumedEarly {
		t.Fatal("consumption modified unfinished ready replacement")
	}
	u.mu.Lock()
	close(done)
	u.mu.Unlock()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("consumption did not resume after ready replacement completed")
	}
	u.mu.Lock()
	current := u.streams[id]
	u.mu.Unlock()
	if current == nil || current.URL != placeholder.URL || !current.FallbackConsumed {
		t.Fatalf("consumed replacement = %+v", current)
	}
	raw, err := os.ReadFile(u.recordPath(id))
	if err != nil {
		t.Fatal(err)
	}
	var saved preparedStream
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.URL != placeholder.URL || !saved.FallbackConsumed {
		t.Fatalf("saved consumed replacement = %+v", saved)
	}
}
