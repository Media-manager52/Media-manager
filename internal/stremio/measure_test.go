package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func measuredFacts(audio ...string) []releaseFact {
	facts := []releaseFact{{Name: "media_measured", Values: []string{"ffprobe"}, State: "observed"}}
	if len(audio) > 0 {
		facts = append(facts, releaseFact{Name: "audio_languages", Values: audio, State: "observed"})
	}
	return facts
}

func TestMeasuredTracksDecideDanishSpeech(t *testing.T) {
	tagged := usenetRelease{Title: "Klaus.2019.1080p.WEB-DL.DKDUB-GRP"}
	if !hasDanishAudio(tagged) {
		t.Fatal("unmeasured dub tag no longer counts")
	}
	tagged.Facts = measuredFacts("en")
	if hasDanishAudio(tagged) {
		t.Fatal("a name tag overruled the measured English track")
	}
	untagged := usenetRelease{Title: "Klaus.2019.GERMAN.1080p.WEB-DL-GRP", Facts: append(measuredFacts(), releaseFact{Name: "language", Values: []string{"Danish"}, State: "observed"})}
	if !hasDanishAudio(untagged) {
		t.Fatal("the indexer's language attribute is ignored for an untagged file")
	}
	if label := speechLabel(usenetRelease{Title: "Klaus.2019.GERMAN.1080p.WEB-DL-GRP", Facts: measuredFacts()}); label != "" {
		t.Fatalf("a name tag still names the speech of a measured file: %q", label)
	}
	measured := usenetRelease{Title: "Klaus.2019.1080p.NF.WEB-DL-GRP", Facts: measuredFacts("en", "da")}
	if !hasDanishAudio(measured) || speechLabel(measured) != "Dansk tale" {
		t.Fatalf("measured Danish track not shown: %q", speechLabel(measured))
	}
}

func TestKidsCardsNeverLeaveTheSpokenLanguageOut(t *testing.T) {
	unknown := streamCard{release: usenetRelease{Title: "Klaus.2019.1080p.NF.WEB-DL-GRP"}, kids: true}
	if !strings.Contains(unknown.text(), unknownSpeech) {
		t.Fatalf("kids card without a language: %q", unknown.text())
	}
	english := streamCard{release: usenetRelease{Title: "Klaus.2019.1080p.NF.WEB-DL-GRP", Facts: measuredFacts("en")}, kids: true}
	if text := english.text(); !strings.Contains(text, "Engelsk tale") || strings.Contains(text, unknownSpeech) {
		t.Fatalf("measured English card: %q", text)
	}
	main := streamCard{release: usenetRelease{Title: "Klaus.2019.1080p.NF.WEB-DL-GRP"}}
	if strings.Contains(main.text(), unknownSpeech) {
		t.Fatal("main profile cards changed")
	}
}

func TestMeasuredCopyLeadsItsCard(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	measuredID := "22222222-2222-4222-8222-222222222222"
	releases := []usenetRelease{
		{ID: choiceID, Title: "Klaus.2019.1080p.NF.WEB-DL-GRP", Indexer: "First", Facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}},
		{ID: measuredID, Title: "Klaus.2019.1080p.NF.WEB-DL-GRP", Indexer: "Second", Facts: append(measuredFacts("da"), releaseFact{Name: "subtitle_languages", Values: []string{"en"}, State: "observed"})},
	}
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": usenetResults{Releases: releases}})
	}))
	defer mm.Close()
	a.cfg.UsenetEnabled = true
	a.cfg.UsenetStateDir = t.TempDir()
	a.mm = newMediaManager(mm.URL, "owner", mm.Client())
	a.usenet = newUsenet(a)
	streams, err := a.usenet.search(context.Background(), target{Kind: "movie", IMDb: "tt0133093"})
	if err != nil || len(streams) != 1 {
		t.Fatalf("streams=%d err=%v", len(streams), err)
	}
	// The card plays and describes the measured copy, never a mix of both.
	if !strings.HasSuffix(streams[0]["url"].(string), "/usenet/"+measuredID) || !strings.Contains(streams[0]["title"].(string), "Dansk tale") || strings.Contains(streams[0]["title"].(string), "Danske undertekster") {
		t.Fatalf("card: %v", streams[0])
	}
	if !a.usenet.choice(measuredID).measured || a.usenet.choice(choiceID).measured {
		t.Fatal("measured flag not kept per upload")
	}
}

func TestMeasureListPicksUnmeasuredCardsOnly(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	a.cfg.MeasureOnOpen = true
	a.cfg.AltMountRoot = t.TempDir()
	a.cfg.MMBaseURL = "http://mm.invalid"
	a.cfg.UsenetEnabled = true
	a.cfg.UsenetStateDir = t.TempDir()
	a.usenet = newUsenet(a)
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	ids := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
	}
	a.usenet.mu.Lock()
	a.usenet.choices[ids[0]] = choiceInfo{indexer: "First", title: "Klaus.2019.1080p-A", target: tgt}
	a.usenet.choices[ids[1]] = choiceInfo{indexer: "First", title: "Klaus.2019.1080p-B", target: tgt, measured: true}
	a.usenet.choices[ids[2]] = choiceInfo{indexer: "treasure-maps", title: "Klaus.2019.1080p-C", target: tgt}
	a.usenet.choices[ids[3]] = choiceInfo{indexer: "First", title: "Other.Title.2019-D", target: target{Kind: "movie", IMDb: "tt0000001"}}
	ids = append(ids, "55555555-5555-4555-8555-555555555555")
	a.usenet.choices[ids[4]] = choiceInfo{indexer: "First", title: "Klaus.S01.1080p-E", target: tgt, seasonPack: true, preferredPack: true}
	// A whole-series pack is not prepared to measure it.
	ids = append(ids, "66666666-6666-4666-8666-666666666666")
	a.usenet.choices[ids[5]] = choiceInfo{indexer: "First", title: "Klaus.S01-S03.1080p-F", target: tgt, seasonPack: true}
	a.usenet.mu.Unlock()
	streams := []map[string]any{}
	for _, id := range ids {
		streams = append(streams, map[string]any{"url": "https://addon.invalid/" + testToken + "/usenet/" + id})
	}
	// A season pack is measured from one episode, and first: it covers the
	// season.
	picked := a.usenet.measureCandidates(tgt, streams, "")
	if len(picked) != 2 || picked[0] != ids[4] || picked[1] != ids[0] {
		t.Fatalf("picked %v", picked)
	}
	a.cfg.MeasureOnOpen = false
	if picked := a.usenet.measureCandidates(tgt, streams, ""); len(picked) != 0 {
		t.Fatalf("measuring while off: %v", picked)
	}
}

func TestMeasureCooldownPerTitle(t *testing.T) {
	var state measureState
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	now := time.Now()
	if !state.claim(tgt, now) || state.claim(tgt, now.Add(time.Minute)) || !state.claim(tgt, now.Add(measureCooldown+time.Second)) {
		t.Fatal("cooldown not applied per title")
	}
}

func TestAReadyCardNeverShowsAnotherUploadsMeasurement(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	a.cfg.UsenetEnabled = true
	a.cfg.UsenetStateDir = t.TempDir()
	a.usenet = newUsenet(a)
	tgt := target{Kind: "movie", IMDb: "tt0133093"}
	title := "Klaus.2019.1080p.NF.WEB-DL-GRP"
	a.usenet.rememberPrepared("/nuvio/"+title+".mm-aaaa/"+title+".mkv", title)
	measuredElsewhere := usenetRelease{ID: "b", Title: title, Indexer: "Second", Facts: append(measuredFacts("da"),
		releaseFact{Name: "measured_path", Values: []string{"/nuvio/" + title + ".mm-bbbb/" + title + ".mkv"}, State: "observed"},
		releaseFact{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"})}
	other := usenetRelease{ID: "a", Title: title, Indexer: "First"}
	group := []streamEntry{{release: other, ready: true}, {release: measuredElsewhere, ready: true}}
	best := a.usenet.pickGroupCopy(tgt, group, true, false)
	if isMeasured(best.release) || hasDanishAudio(best.release) || best.release.value("subtitle_languages") != "" {
		t.Fatalf("the ready card shows another upload's measured facts: %+v", best.release)
	}
	// The measurement of the very file the card plays is shown.
	measuredHere := measuredElsewhere
	measuredHere.Facts = append(measuredFacts("da"), releaseFact{Name: "measured_path", Values: []string{"/nuvio/" + title + ".mm-aaaa/" + title + ".mkv"}, State: "observed"})
	best = a.usenet.pickGroupCopy(tgt, []streamEntry{{release: other, ready: true}, {release: measuredHere, ready: true}}, true, false)
	if !isMeasured(best.release) || !hasDanishAudio(best.release) {
		t.Fatalf("the played file's own measurement is hidden: %+v", best.release)
	}
}

func TestMeasuredSubtitlesOverruleNameTags(t *testing.T) {
	nordic := usenetRelease{Title: "Klaus.2019.NORDiC.1080p.WEB-DL-GRP", Facts: measuredFacts("en")}
	if label := nordic.subtitleLabel(); subtitleEvidenceRank(label) >= 0 || friendlySubtitles(nordic) != "" {
		t.Fatalf("NORDiC tag still claims Danish subtitles for a measured file: %q", label)
	}
	nordic.Facts = append(nordic.Facts, releaseFact{Name: "subtitle_languages", Values: []string{"da", "sv"}, State: "observed"})
	if friendlySubtitles(nordic) != "Danske undertekster" {
		t.Fatalf("measured Danish subtitles: %q", friendlySubtitles(nordic))
	}
}

func TestStatedResolutionWinsOverTheName(t *testing.T) {
	r := usenetRelease{Title: "Movie.2020.2160p.WEB-DL-GRP", Facts: []releaseFact{{Name: "resolution", Values: []string{"1080p"}, State: "observed"}}}
	if got := qualityFromFacts(r); got != "1080p" {
		t.Fatalf("quality = %s", got)
	}
	if got := qualityFromFacts(usenetRelease{Title: "Movie.2020.2160p.WEB-DL-GRP"}); got != "2160p" {
		t.Fatalf("name-only quality = %s", got)
	}
}

func TestMeasuringSkipsTheCardTheListPrewarmPrepares(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	a.cfg.MeasureOnOpen, a.cfg.AltMountRoot, a.cfg.MMBaseURL = true, t.TempDir(), "http://mm.invalid"
	a.cfg.UsenetEnabled, a.cfg.UsenetStateDir = true, t.TempDir()
	a.usenet = newUsenet(a)
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	id := "11111111-1111-4111-8111-111111111111"
	a.usenet.mu.Lock()
	a.usenet.choices[id] = choiceInfo{indexer: "First", title: "Klaus.2019.1080p-A", target: tgt}
	a.usenet.mu.Unlock()
	streams := []map[string]any{{"url": "https://addon.invalid/" + testToken + "/usenet/" + id}}
	if picked := a.usenet.measureCandidates(tgt, streams, id); len(picked) != 0 {
		t.Fatalf("measuring the prewarmed card again: %v", picked)
	}
}

func TestPlayingAMeasuredCardPlaysTheMeasuredUpload(t *testing.T) {
	var prepares atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/streaming/releases/"+choiceID+"/prepare" {
			http.NotFound(w, r)
			return
		}
		prepares.Add(1)
		_, _ = w.Write([]byte(`{"data":{"path":"/nuvio/B/movie.mkv"}}`))
	}))
	defer mm.Close()
	root := t.TempDir()
	for _, dir := range []string{"A", "B"} {
		if err := os.MkdirAll(filepath.Join(root, "nuvio", dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "nuvio", dir, "movie.mkv"), []byte(dir+"23456789"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	title := "Klaus.2019.1080p.NF.WEB-DL-GRP"
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	// Another indexer's copy with the same name was prepared after the list
	// showed the measured copy B.
	a.usenet.rememberPrepared("/nuvio/A/movie.mkv", title)
	a.usenet.mu.Lock()
	a.usenet.choices[choiceID] = choiceInfo{indexer: "Second", title: title, target: tgt, measured: true, measuredPath: "/nuvio/B/movie.mkv"}
	a.usenet.mu.Unlock()
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=0-0")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if prepares.Load() != 1 || w.Body.String() != "B" {
		t.Fatalf("played %q after %d preparations, want the measured upload B", w.Body.String(), prepares.Load())
	}
}

func TestWithoutMeasurementRemovesEveryMeasuredDetail(t *testing.T) {
	r := usenetRelease{Facts: append(measuredFacts("da"),
		releaseFact{Name: "resolution", Values: []string{"1080p"}, State: "observed"},
		releaseFact{Name: "audio_codec", Values: []string{"ac3"}, State: "observed"},
		releaseFact{Name: "size", Values: []string{"5"}, State: "observed"},
		releaseFact{Name: "media_measured_fields", Values: []string{"resolution", "audio_codec"}, State: "observed"})}
	stripped := withoutMeasurement(r)
	if len(stripped.Facts) != 1 || stripped.Facts[0].Name != "size" {
		t.Fatalf("left %+v", stripped.Facts)
	}
}

func TestAStrippedCardPlaysTheReadyFile(t *testing.T) {
	var prepares atomic.Int32
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prepares.Add(1)
		http.NotFound(w, r)
	}))
	defer mm.Close()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nuvio", "A"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nuvio", "A", "movie.mkv"), []byte("A123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), AltMountRoot: root, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, nil, cinemeta{})
	title := "Klaus.2019.1080p.NF.WEB-DL-GRP"
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	a.usenet.rememberPrepared("/nuvio/A/movie.mkv", title)
	measured := usenetRelease{ID: choiceID, Title: title, Indexer: "Second", Facts: append(measuredFacts("da"),
		releaseFact{Name: "measured_path", Values: []string{"/nuvio/B/movie.mkv"}, State: "observed"})}
	a.usenet.rememberChoice(measured, tgt, "Klaus", 2019, false)
	best := a.usenet.pickGroupCopy(tgt, []streamEntry{{release: measured, ready: true}}, true, false)
	if isMeasured(best.release) {
		t.Fatal("measurement of another file kept on a ready card")
	}
	r := httptest.NewRequest("GET", "/"+cfg.AddonToken+"/usenet/"+choiceID, nil)
	r.Header.Set("Range", "bytes=0-0")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, r)
	if w.Body.String() != "A" || prepares.Load() != 0 {
		t.Fatalf("played %q after %d preparations, want the ready file A at once", w.Body.String(), prepares.Load())
	}
}

func TestNordicEnglishSuggestsDanishSpeechUntilMeasured(t *testing.T) {
	nordicEnglish := usenetRelease{Title: "Klaus.2019.NORDiC.ENG.1080p.WEB-DL.H.264-RAPiDCOWS"}
	if got := speechLabel(nordicEnglish); got != maybeDanishSpeech {
		t.Fatalf("NORDiC.ENG speech = %q", got)
	}
	if hasDanishAudio(nordicEnglish) {
		t.Fatal("a name hint counted as certain Danish speech")
	}
	if got := speechLabel(usenetRelease{Title: "Batteries.Not.Included.1987.NORDiC.REMUX.1080p.BluRay-CDB"}); got != "" {
		t.Fatalf("NORDiC alone (Nordic subtitles) suggested speech: %q", got)
	}
	nordicEnglish.Facts = measuredFacts("en")
	if got := speechLabel(nordicEnglish); got != "Engelsk tale" {
		t.Fatalf("measured English NORDiC.ENG upload = %q", got)
	}
	reported := usenetRelease{Title: "Klaus.2019.NORDiC.ENG.1080p-GRP", Facts: []releaseFact{{Name: "audio_languages", Values: []string{"en"}, State: "observed"}}}
	if got := speechLabel(reported); got != "Engelsk tale" {
		t.Fatalf("indexer-reported audio overruled by the name: %q", got)
	}
}

func TestNordicEnglishCardsAreMeasuredFirst(t *testing.T) {
	_, a := newTestAddon(t, &fakeMM{}, t.TempDir())
	a.cfg.MeasureOnOpen, a.cfg.AltMountRoot, a.cfg.MMBaseURL = true, t.TempDir(), "http://mm.invalid"
	a.cfg.UsenetEnabled, a.cfg.UsenetStateDir = true, t.TempDir()
	a.usenet = newUsenet(a)
	tgt := target{Kind: "movie", IMDb: "tt4729430"}
	var streams []map[string]any
	a.usenet.mu.Lock()
	for i := 0; i < 7; i++ {
		id := fmt.Sprintf("%d1111111-1111-4111-8111-111111111111", i)
		title := fmt.Sprintf("Klaus.2019.2160p.WEB-DL-G%d", i)
		if i == 6 {
			title = "Klaus.2019.NORDiC.ENG.1080p.WEB-DL-RAPiDCOWS"
		}
		a.usenet.choices[id] = choiceInfo{indexer: "First", title: title, target: tgt}
		streams = append(streams, map[string]any{"url": "https://addon.invalid/" + testToken + "/usenet/" + id})
	}
	a.usenet.mu.Unlock()
	picked := a.usenet.measureCandidates(tgt, streams, "")
	if len(picked) != measurePerList || picked[0] != "61111111-1111-4111-8111-111111111111" {
		t.Fatalf("picked %v", picked)
	}
}

func TestEachProfileHasItsOwnMeasuringBudget(t *testing.T) {
	var kids, adults measureState
	now := time.Now()
	for i := 0; i < measurePerDay; i++ {
		if !adults.takeBudget(now) {
			t.Fatalf("adult budget ended after %d", i)
		}
	}
	if adults.takeBudget(now) {
		t.Fatal("adult budget exceeded")
	}
	if !kids.takeBudget(now) {
		t.Fatal("the adults used up the kids' budget")
	}
}

func TestDolbyVisionWithoutFallbackIsMarkedAndComesLater(t *testing.T) {
	profile5 := usenetRelease{Title: "Ice.Age.2002.2160p.APPS.WEB-DL.DV.H.265-DRX", Facts: append(measuredFacts("en"),
		releaseFact{Name: "resolution", Values: []string{"2160p"}, State: "observed"},
		releaseFact{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: "observed"},
		releaseFact{Name: "dv_profile", Values: []string{"5"}, State: "observed"},
		releaseFact{Name: "dv_compatibility", Values: []string{"0"}, State: "observed"})}
	profile8 := usenetRelease{Title: "Ice.Age.2002.2160p.WEB-DL.DV.HDR.H.265-GRP", Facts: append(measuredFacts("en"),
		releaseFact{Name: "resolution", Values: []string{"2160p"}, State: "observed"},
		releaseFact{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: "observed"},
		releaseFact{Name: "dv_profile", Values: []string{"8"}, State: "observed"},
		releaseFact{Name: "dv_compatibility", Values: []string{"1"}, State: "observed"})}
	if text := (streamCard{release: profile5}).text(); !strings.Contains(text, dolbyVisionOnlyLabel) {
		t.Fatalf("profile 5 card: %q", text)
	}
	if text := (streamCard{release: profile8}).text(); strings.Contains(text, dolbyVisionOnlyLabel) {
		t.Fatalf("profile 8 card marked: %q", text)
	}
	if !entryLessKind(streamEntry{release: profile8}, streamEntry{release: profile5}, false, false, false) || entryLessKind(streamEntry{release: profile5}, streamEntry{release: profile8}, false, false, false) {
		t.Fatal("profile 5 not after profile 8 at the same resolution")
	}
	entries := []streamEntry{{release: profile5, ready: true, size: 9 << 30}, {release: profile8, size: 9 << 30}}
	if pick := recommendedKind(entries, false); pick != 1 {
		t.Fatalf("▶ Afspil picked the profile 5 copy (%d)", pick)
	}
	// Unmeasured name-only DV is not judged.
	if needsDolbyVision(usenetRelease{Title: "Ice.Age.2002.2160p.WEB-DL.DV.H.265-DRX"}) {
		t.Fatal("name-only DV judged")
	}
}
