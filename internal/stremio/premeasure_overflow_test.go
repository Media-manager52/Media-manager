package stremio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A catalogue pass may prepare many more packs than the watch history holds.
func TestPremeasurePackBeyondHistory(t *testing.T) {
	const release = "Show.S01.NORDiC.ENG.1080p.WEB-DL-A"
	m := &premeasureMM{
		releases: []usenetRelease{{
			ID: idDanish, Title: release, Indexer: "One",
			Facts: []releaseFact{{Name: "release_scope", Values: []string{"season_pack"}, State: "observed"}},
		}},
		audio: map[string][]string{idDanish: {"en", "da"}},
	}
	a := newPremeasureAddonKind(t, m, "en", "series")
	film := a.premeasureFilms()[0]
	if r := a.premeasureOne(context.Background(), film); r.Outcome != premeasureCovered {
		t.Fatalf("first pass: %+v", r)
	}
	for i := 0; i < maxSavedPacks; i++ {
		tt := target{Kind: "series", IMDb: fmt.Sprintf("tt%07d", i+2), Season: 1, Episode: 1}
		a.usenet.rememberPack(choiceInfo{seasonPack: true, target: tt, title: fmt.Sprintf("Other%d.S01", i)}, fmt.Sprintf("/nuvio/other%d/file.mkv", i))
	}
	if len(a.usenet.history.Packs) != maxSavedPacks {
		t.Fatal("watch history changed size")
	}
	// A fresh search returns a new choice token for the same measured release.
	m.mu.Lock()
	m.releases[0].ID = idPlain
	m.measured[idPlain] = m.measured[idDanish]
	m.audio[idPlain] = m.audio[idDanish]
	m.mu.Unlock()
	restarted := newAddon(a.cfg, a.mm, cinemeta{})
	restarted.usenet.loadPremeasured()
	for _, app := range []*addon{a, restarted} {
		if r := app.premeasureOne(context.Background(), film); r.Outcome != premeasureReady || len(m.prepares) != 1 {
			t.Fatalf("after eviction: outcome=%s preparations=%d, want ready and one preparation", r.Outcome, len(m.prepares))
		}
	}
	if err := os.WriteFile(filepath.Join(m.root, "nuvio", idDanish, "Show.S01E02.mkv"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	second := film.target()
	second.Episode = 2
	if cards, ok := restarted.usenet.savedPackStreams(second); !ok || len(cards) != 1 || !strings.Contains(fmt.Sprint(cards[0]["name"], cards[0]["title"]), "Dansk tale") {
		t.Fatal("missing second episode after restart")
	}
	if err := os.Remove(filepath.Join(m.root, "nuvio", idDanish, "movie.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, ok := restarted.usenet.packedEpisode(choiceInfo{seasonPack: true, target: film.target(), title: release}); ok {
		t.Fatal("missing file must not count as ready")
	}
}

func TestCoveredPackRequiresTheMeasuredUpload(t *testing.T) {
	a := newPremeasureAddonKind(t, &premeasureMM{}, "en", "series")
	target := a.premeasureFilms()[0].target()
	const raw = "/nuvio/first/file.mkv"
	pack := savedPack{Kind: "series", IMDb: target.IMDb, Release: "Test.S01", Season: 1, Episode: 1, URL: raw, Path: raw, Measured: true, MeasuredPath: raw, PreparedAt: time.Now()}
	u := a.usenet
	u.premeasured.films = map[string]premeasuredFilm{target.IMDb: {Release: pack.Release, Path: raw, Pack: &pack}}
	if _, ok := u.coveredPack(target); !ok {
		t.Fatal("missing matching pack")
	}
	for _, change := range []func(*savedPack){
		func(p *savedPack) { p.Season++ },
		func(p *savedPack) { p.IMDb = "tt0000099" },
		func(p *savedPack) { p.MeasuredPath = "/nuvio/other/file.mkv" },
		func(p *savedPack) { p.Measured = false },
		func(p *savedPack) { p.PreparedAt = time.Now().Add(-31 * 24 * time.Hour) },
	} {
		bad := pack
		change(&bad)
		u.premeasured.films[target.IMDb] = premeasuredFilm{Release: pack.Release, Path: raw, Pack: &bad}
		if _, ok := u.coveredPack(target); ok {
			t.Fatalf("invalid catalogue pack accepted: %+v", bad)
		}
	}
}
