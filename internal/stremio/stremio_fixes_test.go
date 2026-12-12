package stremio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadyFirstSavedPackCardFallsBackToSearchList(t *testing.T) {
	a := newAddon(config{ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	ep := target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2}
	savedID := "aaaaaaaa-aaaa-4aaa-8aaa-000000000001"
	nextID := "bbbbbbbb-bbbb-4bbb-8bbb-000000000002"

	u.choices[savedID] = choiceInfo{
		target: ep, year: 2024, indexer: "A", title: "Show.S01.1080p-PACK",
		seasonPack: true, seenAt: time.Now(), evidence: "Release tag", healthKey: savedID,
	}
	u.choices[nextID] = choiceInfo{
		target: ep, year: 2024, indexer: "B", title: "Show.S01E02.1080p-ALT",
		seenAt: time.Now(), evidence: "Release tag", healthKey: nextID,
	}
	u.rememberRanks([]streamEntry{{release: usenetRelease{ID: nextID, Title: "Show.S01E02.1080p-ALT"}}})

	cards := a.tvChoices([]map[string]any{
		{"url": a.baseURL() + "/usenet/" + savedID, "name": "Ready"},
		{"url": a.baseURL() + "/usenet/" + nextID, "name": "Alt"},
	})
	if len(cards) != 2 {
		t.Fatalf("cards = %v", cards)
	}
	got, _, ok := u.alternateChoice(savedID, true)
	if !ok || got != nextID {
		t.Fatalf("alternateChoice(savedPack) = (%q, %v), want (%q, true)", got, ok, nextID)
	}
}

func TestStateRecordPruningRemovesExpiredFailedAndReadyFiles(t *testing.T) {
	dir := t.TempDir()
	expiredFailID := "11111111-1111-4111-8111-000000000001"
	recentFailID := "22222222-2222-4222-8222-000000000002"
	expiredReadyID := "33333333-3333-4333-8333-000000000003"
	writeRec := func(id string, p preparedStream, mtime time.Time) string {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, id+".json")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := time.Now().Add(-30 * time.Hour)
	expiredFailPath := writeRec(expiredFailID, preparedStream{Error: "failed", At: old}, old)
	recentFailPath := writeRec(recentFailID, preparedStream{Error: "failed", At: time.Now().Add(-30 * time.Minute)}, time.Now().Add(-30*time.Minute))

	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: dir, AddonToken: testToken}, nil, cinemeta{})
	if _, err := os.Stat(expiredFailPath); !os.IsNotExist(err) {
		t.Fatalf("expired failed record survived startup load: err=%v", err)
	}
	if _, err := os.Stat(recentFailPath); err != nil {
		t.Fatalf("recent failed record should survive startup load: err=%v", err)
	}

	expiredReadyPath := writeRec(expiredReadyID, preparedStream{URL: "/nuvio/Movie/Movie.mkv", At: old}, old)
	a.usenet.pruneExpiredStateRecords()
	if _, err := os.Stat(expiredReadyPath); !os.IsNotExist(err) {
		t.Fatalf("expired ready record survived runtime prune: err=%v", err)
	}
}

func TestRememberPackMergesCompleteSeriesAcrossSeasons(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	s1 := target{Kind: "series", IMDb: "tt7654321", Season: 1, Episode: 1}
	s2 := target{Kind: "series", IMDb: "tt7654321", Season: 2, Episode: 1}
	p1 := "/nuvio/Show.Complete.mm-1/Show.S01E01.mkv"
	p2 := "/nuvio/Show.Complete.mm-1/Show.S02E01.mkv"

	u.rememberPack(choiceInfo{
		target: s1, title: "Show.S01-S02.Complete.1080p", seasonPack: true,
		measured: true, measuredPath: p1, audio: []string{"da"}, subtitles: []string{"da"},
	}, p1)
	u.rememberPack(choiceInfo{
		target: s2, title: "Show.S01-S02.Complete.1080p", seasonPack: true,
		measured: true, measuredPath: p2, audio: []string{"en"}, subtitles: []string{"da"},
	}, p2)
	if len(u.history.Packs) != 1 {
		t.Fatalf("expected 1 merged CompleteSeries pack, got %d", len(u.history.Packs))
	}
	pack := u.history.Packs[0]
	rel, inherited := pack.episodeRelease(1, p1)
	if inherited || !hasDanishAudio(rel) {
		t.Fatalf("season 1 tracks lost after season 2 rememberPack: rel=%+v inherited=%v", rel, inherited)
	}
}

func TestRememberPremeasuredPreservesPackAndSyncsMeasurement(t *testing.T) {
	mount := t.TempDir()
	dir := filepath.Join(mount, "nuvio", "Kids.Show.S01.mm-1")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	ep1 := filepath.Join(dir, "Kids.Show.S01E01.mkv")
	ep2 := filepath.Join(dir, "Kids.Show.S01E02.mkv")
	for _, f := range []string{ep1, ep2} {
		if err := os.WriteFile(f, make([]byte, 2048), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := newAddon(config{KidsMode: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: mount, AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	t1 := target{Kind: "series", IMDb: "tt9988776", Season: 1, Episode: 1}
	t2 := target{Kind: "series", IMDb: "tt9988776", Season: 1, Episode: 2}
	rel1 := "/nuvio/Kids.Show.S01.mm-1/Kids.Show.S01E01.mkv"
	rel2 := "/nuvio/Kids.Show.S01.mm-1/Kids.Show.S01E02.mkv"
	release := "Kids.Show.S01.DANiSH.1080p"

	// Pack was originally saved from E02.
	u.rememberPack(choiceInfo{
		target: t2, title: release, seasonPack: true, danishAudio: true,
		measured: true, measuredPath: rel2, audio: []string{"da"},
	}, rel2)
	u.rememberPremeasured(t1, release)
	// Age out watch history so only coveredPack remains.
	u.mu.Lock()
	u.history.Packs = nil
	u.mu.Unlock()

	pack, ok := u.coveredPack(t1)
	if !ok || !pack.Measured {
		t.Fatalf("coveredPack lost pack saved from E02: pack=%+v ok=%v", pack, ok)
	}

	// Measure E01 with English-only audio and verify coveredPack records the exception.
	u.rememberPackMeasurement(choiceInfo{
		target: t1, title: release, seasonPack: true,
		measured: true, measuredPath: rel1, audio: []string{"en"},
	})
	pack, ok = u.coveredPack(t1)
	if !ok {
		t.Fatal("coveredPack missing after measurement sync")
	}
	rel, inherited := pack.episodeRelease(1, rel1)
	if inherited || hasDanishAudio(rel) {
		t.Fatalf("coveredPack did not record E01 exception: rel=%+v inherited=%v", rel, inherited)
	}
}

func TestForgetMeasurementResetsDolbyVisionAndTracks(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AddonToken: testToken}, nil, cinemeta{})
	u := a.usenet
	id := "44444444-4444-4444-8444-000000000004"
	u.choices[id] = choiceInfo{
		measured: true, measuredPath: "/nuvio/A/A.mkv",
		needsDolbyVision: true, audio: []string{"da"}, subtitles: []string{"da"},
	}
	u.forgetMeasurement(target{Kind: "movie", IMDb: "tt0133093"}, usenetRelease{ID: id, Title: "Movie.1999.1080p"}, "")
	got := u.choices[id]
	if got.measured || got.needsDolbyVision || len(got.audio) != 0 || len(got.subtitles) != 0 {
		t.Fatalf("stale measurement fields survived forgetMeasurement: %+v", got)
	}
}

func TestRecordLibraryDanishSkippedOutsideKidsMode(t *testing.T) {
	a := newAddon(config{KidsMode: false, AddonToken: testToken}, nil, cinemeta{})
	a.recordLibraryDanish(target{Kind: "movie", IMDb: "tt0133093"}, true)
	if len(a.libraryDanish) != 0 {
		t.Fatalf("non-kids addon stored libraryDanish: %v", a.libraryDanish)
	}
}
