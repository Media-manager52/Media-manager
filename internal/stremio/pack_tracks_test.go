package stremio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackLanguagesStayWithMeasuredEpisode(t *testing.T) {
	u := testHistoryService(t)
	folder := "/nuvio/Show.S01/"
	if err := os.MkdirAll(filepath.Join(u.a.cfg.AltMountRoot, folder), 0700); err != nil {
		t.Fatal(err)
	}
	file := func(i int) string { return fmt.Sprintf("%sShow.S01E%02d.mkv", folder, i) }
	for i := 1; i <= 3; i++ {
		if err := os.WriteFile(filepath.Join(u.a.cfg.AltMountRoot, file(i)), []byte("episode"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	info := choiceInfo{seasonPack: true, title: "Show.S01", target: target{Kind: "series", IMDb: "tt1234567", Season: 1, Episode: 1}, measured: true, measuredPath: file(1), audio: []string{"da"}, subtitles: []string{"da"}}
	u.rememberPack(info, file(1))
	info.target.Episode = 2
	info.resolution = "1080p"
	info.audio = []string{"en"}
	info.subtitles = []string{"sv"}
	info.measuredPath = file(2)
	u.rememberPackMeasurement(info)
	// A second observation of episode 1 must not erase the other measurement.
	info.target.Episode = 1
	info.measuredPath = file(1)
	info.resolution = "720p"
	info.audio = []string{"da"}
	info.subtitles = []string{"da"}
	u.rememberPackMeasurement(info)
	restarted := testHistoryService(t)
	restarted.a.cfg = u.a.cfg
	restarted.a.cfg.KidsMode = true
	restarted.loadWatchHistory()
	for i, language := range []string{"da", "en", "da"} {
		ep := info.target
		ep.Episode = i + 1
		cards, ok := restarted.savedPackStreams(ep)
		if !ok || len(cards) != 1 {
			t.Fatalf("episode %d missing", ep.Episode)
		}
		name := cards[0]["name"].(string)
		text := cards[0]["title"].(string)
		if strings.Contains(name, danishAudioBadge) != (i != 1) || strings.Contains(text, "Danske undertekster") != (i != 1) {
			t.Fatalf("episode %d: %s %s", ep.Episode, name, text)
		}
		r, inherited := restarted.history.Packs[0].episodeRelease(1, file(i+1))
		if got, want := qualityFromFacts(r), []string{"720p", "1080p", ""}[i]; got != want {
			t.Errorf("episode %d: resolution %q, want %q", i+1, got, want)
		}
		if r.value("audio_languages") != language || !isMeasured(r) || inherited != (i == 2) {
			t.Fatalf("%d: %+v %t", i, r, inherited)
		}
	}
}

func TestPackTracksBoundedAndSeparate(t *testing.T) {
	p := savedPack{Path: "/nuvio/first/1.mkv", Measured: true, MeasuredPath: "/nuvio/first/1.mkv", Season: 1, MeasuredSeason: 1, AudioLanguages: []string{"da"}}
	for i := 2; i <= 80; i++ {
		old := p
		p.MeasuredPath = fmt.Sprintf("/nuvio/first/%d.mkv", i)
		p.keepTracks(old)
	}
	if len(p.OtherTracks) != maxOtherTracks {
		t.Fatal(len(p.OtherTracks))
	}
	for _, raw := range []string{"/nuvio/other/1.mkv", "/nuvio/other/80.mkv"} {
		if r, _ := p.episodeRelease(1, raw); isMeasured(r) {
			t.Fatal(raw)
		}
	}
}

func TestSeasonLanguagesStayInUploadAndSeason(t *testing.T) {
	const first = "/nuvio/pack/Show.S01E01.mkv"
	p := savedPack{Path: first, Episode: 1, Season: 1, CompleteSeries: true, Measured: true, MeasuredPath: first, MeasuredSeason: 1, AudioLanguages: []string{"da"}, SubtitleLanguages: []string{"sv"}}
	for n := 2; n <= 30; n++ {
		r, inherited := p.episodeRelease(1, fmt.Sprintf("/nuvio/pack/Show.S01E%02d.mkv", n))
		if !inherited || measuredPath(r) != first || r.value("audio_languages") != "da" || r.value("subtitle_languages") != "sv" {
			t.Fatal(n, r)
		}
	}
	if r, _ := p.episodeRelease(2, "/nuvio/pack/Show.S02E01.mkv"); isMeasured(r) {
		t.Fatal("crossed seasons")
	}
	if r, _ := p.episodeRelease(1, "/nuvio/different/Show.S01E02.mkv"); isMeasured(r) {
		t.Fatal("crossed uploads")
	}
}
