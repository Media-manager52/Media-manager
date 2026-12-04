package stremio

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testHistoryService(t *testing.T) *usenetService {
	t.Helper()
	dir := t.TempDir()
	a := &addon{cfg: config{UsenetStateDir: dir, AltMountRoot: dir}}
	return &usenetService{a: a}
}

func TestWatchHistoryPersistsAndMovesLatestToFront(t *testing.T) {
	u := testHistoryService(t)
	first := choiceInfo{indexer: "OldBoys", title: "Seal.Team.S01.NORDiC.720p", displayTitle: "SEAL Team", year: 2017, target: target{Kind: "series", IMDb: "tt6473344", Season: 1, Episode: 1}, seasonPack: true}
	second := choiceInfo{indexer: "OldBoys", title: "Seal.Team.S01.NORDiC.720p", displayTitle: "SEAL Team", year: 2017, target: target{Kind: "series", IMDb: "tt6473344", Season: 1, Episode: 2}, seasonPack: true}
	u.recordPlayback(first)
	u.recordPlayback(second)
	u.history.Entries[1].PlayedAt = time.Now().Add(-3 * time.Minute)
	u.recordPlayback(first)
	if len(u.history.Entries) != 2 || u.history.Entries[0].Episode != 1 {
		t.Fatalf("entries = %+v", u.history.Entries)
	}
	reloaded := testHistoryService(t)
	reloaded.a.cfg.UsenetStateDir = u.a.cfg.UsenetStateDir
	reloaded.loadWatchHistory()
	if len(reloaded.history.Entries) != 2 || reloaded.history.Entries[0].Title != "SEAL Team" {
		t.Fatalf("reloaded entries = %+v", reloaded.history.Entries)
	}
}

func TestPackedEpisodeFindsSiblingFromSavedPack(t *testing.T) {
	u := testHistoryService(t)
	packDir := filepath.Join(u.a.cfg.AltMountRoot, "nuvio", "pack", "release", "Season 1")
	if err := os.MkdirAll(packDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Show.S01E01.1080p.mkv", "Show.S01E02.1080p.mkv", "Show.S01E02.1080p.srt"} {
		if err := os.WriteFile(filepath.Join(packDir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	u.history.Packs = []savedPack{{Kind: "series", IMDb: "tt1234567", Season: 1, Release: "Show.S01.NORDiC.1080p", URL: "/nuvio/pack/release/Season 1/Show.S01E01.1080p.mkv", Path: "/nuvio/pack/release/Season 1/Show.S01E01.1080p.mkv", Episode: 1, PreparedAt: time.Now()}}
	info := choiceInfo{title: "Show.S01.NORDiC.1080p", target: target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2}, seasonPack: true}
	got, ok := u.packedEpisode(info)
	if !ok {
		t.Fatal("saved pack episode was not found")
	}
	if got != "/nuvio/pack/release/Season 1/Show.S01E02.1080p.mkv" {
		t.Fatalf("path = %q", got)
	}
}

func TestSeasonPackDetection(t *testing.T) {
	for _, title := range []string{"Show.S01.NORDiC.1080p", "Show.S01.COMPLETE.1080p", "Show.S02.1080p.WEB-DL"} {
		if !isSeasonPack(title) {
			t.Fatalf("%q was not detected as a pack", title)
		}
	}
	for _, title := range []string{"Show.S01E01.1080p", "Show.2025.1080p", "Show.S01E01.NORDiC"} {
		if isSeasonPack(title) {
			t.Fatalf("%q was incorrectly detected as a pack", title)
		}
	}
}

func TestCompleteSeriesPackCanServeLaterSeason(t *testing.T) {
	u := testHistoryService(t)
	for _, dir := range []string{"Season 1", "Season 2"} {
		if err := os.MkdirAll(filepath.Join(u.a.cfg.AltMountRoot, "nuvio", "complete", "release", dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(u.a.cfg.AltMountRoot, "nuvio", "complete", "release", "Season 1", "Show.S01E01.1080p.mkv"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(u.a.cfg.AltMountRoot, "nuvio", "complete", "release", "Season 2", "Show.S02E03.1080p.mkv"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	streamURL := "http://altmount:8080/api/files/stream?download_key=key&path=" + url.QueryEscape("/nuvio/complete/release/Season 1/Show.S01E01.1080p.mkv")
	u.history.Packs = []savedPack{{Kind: "series", IMDb: "tt1234567", Season: 1, CompleteSeries: true, Release: "Show.S01-S05.1080p", URL: streamURL, Path: "/nuvio/complete/release/Season 1/Show.S01E01.1080p.mkv", Episode: 1, PreparedAt: time.Now()}}
	got, ok := u.savedPackStreams(target{Kind: "series", IMDb: "tt1234567", Season: 2, Episode: 3})
	if !ok || len(got) != 1 {
		t.Fatal("complete-series pack did not serve a later season")
	}
	parsed, _ := url.Parse(got[0]["url"].(string))
	_ = parsed
}

// A flat pack keeps its episodes directly in the release folder. The next
// episode must come from that folder, never from another prepared release in
// the same AltMount category (Kill Jackie S01E02 once played Alle Elsker
// Rasmus S01E02 this way).
func TestPackedEpisodeStaysInsideFlatPack(t *testing.T) {
	u := testHistoryService(t)
	files := map[string][]string{
		"Alle.Elsker.Rasmus.S01.mm-1/Alle.Elsker.Rasmus.S01": {"Alle.Elsker.Rasmus.S01E02.mkv"},
		"Kill.Jackie.S01.mm-2":                               {"Kill.Jackie.S01E01.mkv", "Kill.Jackie.S01E02.mkv"},
	}
	for dir, names := range files {
		full := filepath.Join(u.a.cfg.AltMountRoot, "nuvio", filepath.FromSlash(dir))
		if err := os.MkdirAll(full, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(full, name), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := "/nuvio/Kill.Jackie.S01.mm-2/Kill.Jackie.S01E01.mkv"
	u.history.Packs = []savedPack{{Kind: "series", IMDb: "tt35726020", Season: 1, Release: "Kill.Jackie.S01", URL: first, Path: first, Episode: 1, PreparedAt: time.Now()}}
	info := choiceInfo{title: "Kill.Jackie.S01", target: target{Kind: "series", IMDb: "tt35726020", Season: 1, Episode: 2}, seasonPack: true}
	got, ok := u.packedEpisode(info)
	if !ok || got != "/nuvio/Kill.Jackie.S01.mm-2/Kill.Jackie.S01E02.mkv" {
		t.Fatalf("path = %q, %v", got, ok)
	}
	// An episode the pack does not have must not be found elsewhere.
	info.target.Episode = 3
	if got, ok := u.packedEpisode(info); ok {
		t.Fatalf("missing episode resolved to %q", got)
	}
}
