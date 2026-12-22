package stremio

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
	for _, title := range []string{
		"Show.S01.NORDiC.1080p",
		"Show.S01.COMPLETE.1080p",
		"Show.S02.1080p.WEB-DL",
		"Show.S01E01-E08.1080p.WEB-DL",
		"Show.S01E01-08.1080p.WEB-DL",
		"Show.S01E01 - E08.1080p.WEB-DL",
		"Show.S01.E01-E08.1080p.WEB-DL",
		"Show.S01E01E02.1080p.WEB-DL",
		"Show.Complete.Season.1.1080p.WEB-DL",
		"Show.Season.1.Complete.1080p.WEB-DL",
		"Show.The.Complete.First.Season.1080p",
		"Show.Season.01.1080p.WEB-DL",
		"Show.Complete.Series.1080p.BluRay",
	} {
		if !isSeasonPack(title) {
			t.Fatalf("%q was not detected as a pack", title)
		}
	}
	for _, title := range []string{
		"Show.S01E01.1080p",
		"Show.S01.E01.1080p",
		"Show.S01_E01.1080p",
		"Show.Season.1.Episode.2.1080p",
		"Season.of.the.Witch.2011.1080p",
		"Show.2025.1080p",
		"Show.S01E01.NORDiC",
		"Show.S01E01-2024.1080p",
		"Show.S01E01-1080p",
	} {
		if isSeasonPack(title) {
			t.Fatalf("%q was incorrectly detected as a pack", title)
		}
	}
}

func TestSeasonPackScopeAndNeverStoredInPreparedTitles(t *testing.T) {
	state := t.TempDir()
	root := t.TempDir()
	cfg := config{UsenetEnabled: true, UsenetStateDir: state, AltMountRoot: root}
	a := newAddon(cfg, nil, cinemeta{})

	scoped := usenetRelease{
		ID:      choiceID,
		Title:   "MiniSeries.2024.1080p.WEB-DL",
		Indexer: "NZBFinder",
		Facts:   []releaseFact{{Name: "release_scope", Values: []string{"season_pack"}, State: "observed"}},
	}
	a.usenet.rememberChoice(scoped, target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}, "MiniSeries", 2024, false)
	if info := a.usenet.choice(choiceID); !info.seasonPack {
		t.Fatalf("release_scope=season_pack was not marked as seasonPack: %+v", info)
	}

	for _, tc := range []struct {
		raw   string
		title string
	}{
		{"/nuvio/Show.S01E01-E08.1080p/Show.S01E01.mkv", "Show.S01E01-E08.1080p"},
		{"/nuvio/Show.Complete.Season.1.1080p/Show.S01E01.mkv", "Show.Complete.Season.1.1080p"},
		{"/nuvio/Show.S01E01-E08.1080p/Show.S01E01.mkv", "Unmarked.Title"},
	} {
		a.usenet.rememberPrepared(tc.raw, tc.title)
		if _, ok := a.usenet.preparedFor(tc.title); ok {
			t.Fatalf("pack %q was stored in preparedTitles", tc.title)
		}
	}

	// Persisted choice marked SeasonPack must also stay out of preparedTitles on restart.
	raw, err := json.Marshal(preparedStream{
		URL: "/nuvio/MiniSeries.2024.1080p.WEB-DL/ep1.mkv",
		At:  time.Now(),
		Choice: &storedChoiceInfo{
			Release:    "MiniSeries.2024.1080p.WEB-DL",
			SeasonPack: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, choiceID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	restarted := newAddon(cfg, nil, cinemeta{})
	if _, ok := restarted.usenet.preparedFor("MiniSeries.2024.1080p.WEB-DL"); ok {
		t.Fatal("season_pack choice was loaded into preparedTitles on restart")
	}
}

func TestEpisodeFromPackSkipsExtrasMatchesVariantsAndPicksLargest(t *testing.T) {
	writeFile := func(t *testing.T, root, rel string, size int) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, size), 0600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("skips extras and picks largest", func(t *testing.T) {
		u := testHistoryService(t)
		base := "nuvio/Show.S01.1080p"
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E01.mkv", 100)
		// Extra folders and extra filenames must be ignored even if larger.
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Sample/Show.S01E02.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Extras/Show.S01E02.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Featurettes/Show.S01E02.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Trailers/Show.S01E02.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E02-sample.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E02.Trailer.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E02.Featurette.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E02.Extras.mkv", 5000)
		// Two real matching files: must choose the larger one.
		writeFile(t, u.a.cfg.AltMountRoot, base+"/alt/Show.S01E02.720p.mkv", 300)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Season 1/Show.S01E02.1080p.mkv", 2000)

		pack := savedPack{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1, Release: "Show.S01.1080p", URL: "/" + base + "/Show.S01E01.mkv", Path: "/" + base + "/Show.S01E01.mkv", PreparedAt: time.Now()}
		got, ok := u.episodeFromPack(pack, 1, 2)
		if !ok || got != "/"+base+"/Season 1/Show.S01E02.1080p.mkv" {
			t.Fatalf("episodeFromPack = %q, %v", got, ok)
		}
	})

	for _, tc := range []struct {
		name     string
		filename string
		episode  int
		wantOK   bool
	}{
		{"compact", "Show.S01E02.1080p.mkv", 2, true},
		{"dot", "Show.S01.E02.1080p.mkv", 2, true},
		{"space", "Show S01 E02 1080p.mkv", 2, true},
		{"underscore", "Show_S01_E02_1080p.mkv", 2, true},
		{"dash range E", "Show.S01E01-E02.1080p.mkv", 2, true},
		{"dash range numeric", "Show.S01E01-03.1080p.mkv", 2, true},
		{"double E", "Show.S01E01E02.1080p.mkv", 2, true},
		{"range excludes later", "Show.S01E01-E02.1080p.mkv", 3, false},
		{"double E excludes later", "Show.S01E01E02.1080p.mkv", 3, false},
		{"codec number not range", "Show.S01E01-264.1080p.mkv", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := testHistoryService(t)
			base := "nuvio/Show.S01.1080p"
			writeFile(t, u.a.cfg.AltMountRoot, base+"/Show.S01E01.mkv", 100)
			writeFile(t, u.a.cfg.AltMountRoot, base+"/"+tc.filename, 500)
			pack := savedPack{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1, Release: "Show.S01.1080p", URL: "/" + base + "/Show.S01E01.mkv", Path: "/" + base + "/Show.S01E01.mkv", PreparedAt: time.Now()}
			got, ok := u.episodeFromPack(pack, 1, tc.episode)
			if ok != tc.wantOK {
				t.Fatalf("%s (ep %d): ok=%v (%q), want %v", tc.filename, tc.episode, ok, got, tc.wantOK)
			}
			if tc.wantOK && got != "/"+base+"/"+tc.filename {
				t.Fatalf("%s: got %q", tc.filename, got)
			}
		})
	}

	t.Run("show named Trailer Park Boys", func(t *testing.T) {
		u := testHistoryService(t)
		base := "nuvio/Trailer.Park.Boys.S01.1080p"
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Trailer.Park.Boys.S01E01.mkv", 100)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Trailer.Park.Boys.S01E02.Trailer.mkv", 5000)
		writeFile(t, u.a.cfg.AltMountRoot, base+"/Trailer.Park.Boys.S01E02.1080p.mkv", 1000)
		pack := savedPack{Kind: "series", IMDb: "tt0290988", Season: 1, Episode: 1, Release: "Trailer.Park.Boys.S01.1080p", URL: "/" + base + "/Trailer.Park.Boys.S01E01.mkv", Path: "/" + base + "/Trailer.Park.Boys.S01E01.mkv", PreparedAt: time.Now()}
		got, ok := u.episodeFromPack(pack, 1, 2)
		if !ok || got != "/"+base+"/Trailer.Park.Boys.S01E02.1080p.mkv" {
			t.Fatalf("Trailer Park Boys: got %q, %v", got, ok)
		}
	})
}

func TestSavedPackPersistsMetadataAndBackwardsCompatibleJSON(t *testing.T) {
	u := testHistoryService(t)
	packDir := filepath.Join(u.a.cfg.AltMountRoot, "nuvio", "Show.S01.1080p.WEB-DL")
	if err := os.MkdirAll(packDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Show.S01E01.mkv", "Show.S01E02.mkv"} {
		if err := os.WriteFile(filepath.Join(packDir, name), []byte("video"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const packSize = int64(14 << 30)
	info := choiceInfo{
		indexer:      "NZBFinder",
		title:        "Show.S01.1080p.WEB-DL",
		displayTitle: "Show",
		year:         2025,
		evidence:     "🇩🇰 Danish subtitles · Indexer reported",
		danishAudio:  true,
		size:         packSize,
		target:       target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1},
		seasonPack:   true,
	}
	u.rememberPack(info, "/nuvio/Show.S01.1080p.WEB-DL/Show.S01E01.mkv")

	reloaded := testHistoryService(t)
	reloaded.a.cfg.UsenetStateDir = u.a.cfg.UsenetStateDir
	reloaded.a.cfg.AltMountRoot = u.a.cfg.AltMountRoot
	reloaded.loadWatchHistory()
	if len(reloaded.history.Packs) != 1 {
		t.Fatalf("packs = %+v", reloaded.history.Packs)
	}
	gotPack := reloaded.history.Packs[0]
	if gotPack.Evidence != info.evidence || !gotPack.DanishAudio || gotPack.Size != packSize {
		t.Fatalf("reloaded pack metadata = %+v", gotPack)
	}
	streams, ok := reloaded.savedPackStreams(target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2})
	if !ok || len(streams) != 1 {
		t.Fatalf("savedPackStreams failed: %v %v", streams, ok)
	}
	title := streams[0]["title"].(string)
	for _, want := range []string{"Ligger klar", "Dansk tale", "Danske undertekster", "Hele sæson 1 i én pakke", "14 GB"} {
		if !strings.Contains(title, want) {
			t.Fatalf("saved pack title %q missing %q", title, want)
		}
	}
	hints := streams[0]["behaviorHints"].(map[string]any)
	if hints["videoSize"] != packSize {
		t.Fatalf("videoSize = %v, want %d", hints["videoSize"], packSize)
	}

	// Legacy watch-history.json without evidence/danish_audio/size still loads cleanly.
	legacyDir := t.TempDir()
	legacy := `{"version":1,"packs":[{"kind":"series","imdb":"tt1234567","title":"Show","season":1,"release":"Show.S01.1080p.WEB-DL","indexer":"NZBFinder","url":"/nuvio/Show.S01.1080p.WEB-DL/Show.S01E01.mkv","path":"/nuvio/Show.S01.1080p.WEB-DL/Show.S01E01.mkv","episode":1,"prepared_at":"` + time.Now().UTC().Format(time.RFC3339) + `"}]}`
	if err := os.WriteFile(filepath.Join(legacyDir, watchHistoryFile), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	oldSvc := testHistoryService(t)
	oldSvc.a.cfg.UsenetStateDir = legacyDir
	oldSvc.a.cfg.AltMountRoot = u.a.cfg.AltMountRoot
	oldSvc.loadWatchHistory()
	legacyStreams, ok := oldSvc.savedPackStreams(target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 2})
	if !ok || len(legacyStreams) != 1 {
		t.Fatalf("legacy saved pack failed: %v %v", legacyStreams, ok)
	}
	if _, hasSize := legacyStreams[0]["behaviorHints"].(map[string]any)["videoSize"]; hasSize {
		t.Fatalf("legacy pack unexpectedly set videoSize: %v", legacyStreams[0]["behaviorHints"])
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

	// The same pack when its name has no season numbers.
	u.history.Packs = nil
	u.rememberPack(choiceInfo{target: target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}, seasonPack: true, title: "Show.Complete.Series.1080p.BluRay-GRP"}, "/nuvio/complete/release/Season 1/Show.S01E01.1080p.mkv")
	if got, ok := u.savedPackStreams(target{Kind: "series", IMDb: "tt1234567", Season: 2, Episode: 3}); !ok || len(got) != 1 {
		t.Fatal("a pack named Complete Series did not serve a later season")
	}
}

func TestWholeSeriesPacksAreRecognised(t *testing.T) {
	for title, want := range map[string]bool{
		"Show.S01-S05.1080p.BluRay":             true,
		"Show.S01-05.1080p.BluRay":              true,
		"Show.Complete.Series.1080p.BluRay":     true,
		"Show.The.Complete.Series.1080p.WEB-DL": true,
		"Show.Season.1-5.1080p.BluRay":          true,
		"Show Season 1 to Season 5 1080p":       true,
		"Show.Seasons.1.to.5.1080p":             true,
		"Show Seasons 1 - 5 1080p":              true,
		"Show.S01.to.S05.1080p":                 true,
		"Show.S01.S02.S03.1080p":                true,
		// One season, whatever else the name says.
		"Show.S01.Complete.Series.1080p":      false,
		"Show.Season.1.Complete.Series.1080p": false,
		"Show.S01.COMPLETE.1080p":             false,
		"Show.Complete.Season.1.1080p":        false,
		"Show.S01E01.1080p":                   false,
		"Show.Season.1.1080p":                 false,
		"Show Season 1 - 1080p":               false,
		"Show.Season.1-720p":                  false,
		"Show Season 2 - 05 1080p":            false,
		"Show.Season.10.1080p":                false,
		"Show.S01.1080p.H.264-S02":            false,
		"Show.S01E01.S01E02.1080p":            false,
	} {
		if got := coversSeveralSeasons(title); got != want {
			t.Errorf("coversSeveralSeasons(%q) = %v, want %v", title, got, want)
		}
	}
	for title, want := range map[string]string{"Show.Complete.Series.1080p.BluRay": "Hele serien i én pakke", "Show.Season.1-2.1080p.BluRay": "Flere sæsoner i én pakke"} {
		if got := friendlyPack(usenetRelease{Title: title}); got != want {
			t.Errorf("%s: label = %q", title, got)
		}
	}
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
