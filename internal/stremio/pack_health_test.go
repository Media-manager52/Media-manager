package stremio

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBrokenPackFileStaysOutOfReadyLists(t *testing.T) {
	cfg := config{ReadyFirst: true, UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), AddonToken: testToken}
	u := newAddon(cfg, nil, cinemeta{}).usenet
	first := "/nuvio/pack/Show.S01E01.mkv"
	second := "/nuvio/pack/Show.S01E02.mkv"
	other := "/nuvio/other/Show.S01E02.mkv"
	for _, raw := range []string{first, second, other} {
		name := filepath.Join(cfg.AltMountRoot, raw)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	info := choiceInfo{target: target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}, seasonPack: true, title: "Show.S01.1080p", indexer: "A"}
	u.rememberPack(info, first)
	sibling := info.target
	info.target.Episode = 2
	cards, ok := u.savedPackStreams(info.target)
	if !ok {
		t.Fatal("missing initial episode")
	}
	key := "series:" + info.target.stremioID()
	u.a.streamsCache[key] = streamCacheEntry{streams: cards, until: time.Now().Add(time.Minute)}
	id := readyChoiceID(info.target, second)
	u.markUnhealthyChoice(id, second, u.choice(id))
	if _, ok := u.a.streamsCache[key]; ok {
		t.Error("cached broken episode")
	}
	for pass := range 2 {
		if _, ok := u.savedPackStreams(info.target); ok {
			t.Errorf("pass %d: offered damaged file as ready", pass)
		}
		if _, ok := u.packedEpisode(info); ok {
			t.Errorf("pass %d: reused damaged episode", pass)
		}
		if _, ok := u.savedPackStreams(sibling); !ok {
			t.Fatal("healthy sibling disappeared")
		}
		if _, err := u.prepare(t.Context(), id); !safePreparationFailure(err) {
			t.Errorf("pass %d: old link lost its failure", pass)
		}
		if pass == 0 {
			u = newAddon(cfg, nil, cinemeta{}).usenet
		}
	}
	if !u.sourceUnhealthy(t.Context(), second) {
		t.Fatal("old link forgot the confirmed fault")
	}
	if err := u.persistReadyChoice(id, second, info.target, info); err == nil {
		t.Fatal("late listing overwrote failure")
	}
	u.rememberPack(info, other)
	if raw, ok := u.packedEpisode(info); !ok || raw != other {
		t.Fatal("different upload blocked")
	}
}

func TestPackFileBlockExpires(t *testing.T) {
	u := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir()}, nil, cinemeta{}).usenet
	raw := "/nuvio/show/Show.S01E01.mkv"
	file := filepath.Join(u.a.cfg.AltMountRoot, raw)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	pack := savedPack{URL: raw, Season: 1, Episode: 1}
	u.evictPreparedByPath(raw)
	if _, ok := u.episodeFromPack(pack, 1, 1); ok {
		t.Fatal("original episode still ready")
	}
	u.blocked[fileHealthKey(raw)] = time.Now().Add(-blockedReleaseTTL - time.Second)
	if _, ok := u.episodeFromPack(pack, 1, 1); !ok {
		t.Fatal("expired file block still active")
	}
	if u.sourceUnhealthy(t.Context(), raw) {
		t.Fatal("unavailable check revived expired block")
	}
}
