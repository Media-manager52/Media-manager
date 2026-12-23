package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestTitleAudioCodesReadOnlyTags(t *testing.T) {
	for _, test := range []struct {
		title    string
		codes    string
		multi    bool
		original bool
	}{
		{"Film.2021.German.DL.1080p.WEB-DL", "de", false, true},
		{"Film.2021.German.DTS.DL.1080p.BluRay", "de", false, true},
		{"Film.2021.German.AC3D.ML.1080p.BluRay", "de", true, false},
		{"Film.2021.German.1080p.WEB-DL", "de", false, false},
		{"Film.2021.iTA.ENG.1080p.BluRay", "it en", false, false},
		{"Show.S01E05.The.German.Doctor.1080p.WEB-DL", "", false, false},
		{"Show.S01E02.French.Connection.German.DD51.DL.1080p", "de", false, true},
		{"Show.S02E11.The.Chinese.Restaurant.1080p.AMZN.WEB-DL", "", false, false},
		{"Show.S02E20.GERMAN.DL.ANiME.1080p.WEB", "de", false, true},
		{"Film.2010.BRRip.HC.Eng.SUBS.720p", "", false, false},
		{"Film.2013.1080p.ita.eng.AC3.5.1.sub.ita.eng-GRP", "it en", false, false},
		{"Film.2016.1080p.BluRay.Multi.Subs", "", false, false},
		{"Film.2016.MULTi.1080p.BluRay", "", true, false},
		{"Show.S01E05.SUB.ITA.1080p.WEB-DL", "", false, false},
		{"Show.S01E05.SUBTITLES.ITA.DVDRip.XviD-GRP", "", false, false},
		{"Show.S01E05.ENG.SUBTITLES.ITA.DVDRip.XviD-GRP", "it", false, false},
		{"Show.S01E05.ENG.1080.GERMAN.WEB-DL", "en de", false, false},
		{"Show.S01E05.MULTi.1080.GERMAN.WEB-DL", "de", true, false},
		{"Show.S01E05.The.German.Doctor.HDTV.x264-GRP", "", false, false},
		{"Show.S01E05.GERMAN.HDTV.x264-GRP", "de", false, false},
		{"The.Italian.Job.1080i.HDTV.H264", "", false, false},
	} {
		codes, multi, _, original := titleAudioCodes(test.title)
		if strings.Join(codes, " ") != test.codes || multi != test.multi || original != test.original {
			t.Errorf("%s: %v multi=%v original=%v", test.title, codes, multi, original)
		}
	}
}

func TestForeignDub(t *testing.T) {
	for _, test := range []struct {
		title, original string
		facts           []releaseFact
		want            bool
	}{
		{title: "Film.2021.German.1080p.WEB", original: "en", want: true},
		{title: "Film.2021.FRENCH.1080p.WEB", original: "en", want: true},
		{title: "Film.2021.German.1080p.WEB", original: "de"},
		{title: "Film.2021.KOREAN.1080p.WEB", original: "ko"},
		{title: "Film.2021.CHINESE.1080p.WEB", original: "cn"},
		{title: "Film.2021.NORWEGiAN.1080p.WEB", original: "nb"},
		{title: "Film.2021.TAMIL.2160p.WEB", original: "en", want: true},
		{title: "Film.2021.1080p", original: "en", facts: []releaseFact{{Name: "audio_languages", Values: []string{"none"}, State: "observed"}}},
		// Nothing certain about the original language, or nothing stated.
		{title: "Film.2021.German.1080p.WEB"},
		{title: "Film.2021.1080p.WEB", original: "en"},
		// The original is there as well.
		{title: "Film.2021.German.DL.1080p.WEB", original: "en"},
		{title: "Film.2021.MULTi.FRENCH.1080p.WEB", original: "en"},
		{title: "Film.2021.iTA.ENG.1080p.WEB", original: "en"},
		{title: "Film.2021.ENGLISH.1080p.WEB", original: "ko"},
		// Danish evidence always wins.
		{title: "Film.2021.NORDiC.SWEDiSH.1080p.WEB", original: "en"},
		{title: "Film.2021.SWEDiSH.1080p", original: "en", facts: []releaseFact{{Name: "subtitle_languages", Values: []string{"da"}, State: "observed"}}},
		{title: "Film.2021.German.1080p", original: "en", facts: []releaseFact{{Name: "audio_languages", Values: []string{"de", "en"}, State: "observed"}}},
		{title: "Film.2021.1080p", original: "en", facts: []releaseFact{{Name: "audio_languages", Values: []string{"de"}, State: "observed"}}, want: true},
		// The measured file decides over the name.
		{title: "Film.2021.German.1080p", original: "en", facts: []releaseFact{{Name: measuredFactName, Values: []string{"file"}, State: "observed"}, {Name: "audio_languages", Values: []string{"en"}, State: "observed"}}},
	} {
		if got := foreignDub(usenetRelease{Title: test.title, Facts: test.facts}, test.original); got != test.want {
			t.Errorf("%s (original %q, %v): %v", test.title, test.original, test.facts, got)
		}
	}
}

func lastResortEntries(titles ...string) []streamEntry {
	entries := []streamEntry{}
	for i, title := range titles {
		release := usenetRelease{ID: title, Title: title}
		release.lastResort = lastResort(release, "Film", "en")
		entries = append(entries, streamEntry{release: release, size: int64(10-i) << 30})
	}
	return entries
}

func TestForeignAndStereoCopiesComeLast(t *testing.T) {
	entries := lastResortEntries(
		"Film.2021.3D.HSBS.2160p.BluRay.x265-A", "Film.2021.German.2160p.BluRay.x265-B", "Film.2021.1080p.WEB-DL.x264-C", "Film.2021.German.DL.720p.WEB-DL.x264-D")
	entries[1].ready = true
	for _, kids := range []bool{false, true} {
		sorted := slices.Clone(entries)
		slices.SortStableFunc(sorted, func(a, b streamEntry) int {
			if entryLessKind(a, b, kids, true, false) {
				return -1
			}
			return 1
		})
		order := ""
		for _, entry := range sorted {
			order += entry.release.Title[len(entry.release.Title)-1:]
		}
		if order != "CDBA" {
			t.Errorf("kids=%v order %s", kids, order)
		}
	}
	shown, roles := highlight(entries, false, true, "movie")
	if !strings.HasSuffix(shown[0].release.Title, "-C") || roles[0] != cardRecommended {
		t.Errorf("recommended %s", shown[0].release.Title)
	}
	// They are still offered, and are the choice when nothing else is there.
	if shown, roles := highlight(entries[1:2], false, false, "movie"); len(shown) != 1 || roles[0] != cardRecommended {
		t.Error("the only copy is not offered")
	}
}

func TestForeignCardSaysSoAndStaysDownOnA4KDevice(t *testing.T) {
	entries := lastResortEntries("Film.2021.1080p.WEB-DL.x264-C", "Film.2021.German.2160p.BluRay.x265-B", "Film.2021.3D.HSBS.2160p.BluRay-A")
	cards := []map[string]any{}
	for _, entry := range entries {
		card := streamCard{release: entry.release}
		cards = append(cards, map[string]any{"name": card.name(), "title": card.text(), "behaviorHints": map[string]any{"filename": entry.release.Title + ".mkv"}})
	}
	if text := cards[1]["title"].(string); !strings.HasPrefix(text, "Kun tysk tale") {
		t.Errorf("card text %q", text)
	}
	if text := cards[2]["title"].(string); !strings.Contains(text, stereoOnlyLabel) {
		t.Errorf("card text %q", text)
	}
	orderForDevice(cards, Device4K, false)
	if text := cards[0]["name"].(string); !strings.Contains(text, "1080p") {
		t.Errorf("first on a 4K device: %q", text)
	}
}

func TestStereoPictureUnlessTheFilmIsNamedSo(t *testing.T) {
	for _, test := range []struct {
		title, display string
		want           bool
	}{
		{"Film.2014.3D.1080p.BluRay", "Film", true},
		{"Film.2014.1080p.Half-SBS.BluRay", "Film", true},
		{"Film.2014.1080p.HOU.BluRay", "Film", true},
		{"Texas.Chainsaw.3D.2013.1080p", "Texas Chainsaw 3D", false},
		{"Texas.Chainsaw.3D.2013.HSBS.1080p", "Texas Chainsaw 3D", true},
		{"Film.2014.Auro.3D.1080p", "Film", false},
		{"Alone.Australia.S01E01.1080p.SBS.WEB-DL.H.264", "Alone Australia", false},
		{"Spy.Kids.3D.Game.Over.2003.1080p.BluRay", "Spy Kids 3-D: Game Over", false},
		{"Film.2014.1080p.AC3D", "Film", false},
	} {
		if got := stereoPicture(test.title, test.display); got != test.want {
			t.Errorf("%s: %v", test.title, got)
		}
	}
}

func TestCinemaCopy(t *testing.T) {
	for title, want := range map[string]bool{
		"Film.2024.1080p.HDTC.x264": true, "Film.2024.TELECINE.x264": true, "Film.2024.HQCAM.x264": true, "Film.2024.HDTSRip.x264": true,
		"Film.2024.TSRip.x264": true, "Film.2024.DVDSCR.XviD": true, "Film.2024.SCREENER.x264": true, "Film.2024.PreDVD.x264": true,
		"Film.2024.CAM.x264": true, "Film.2024.TS.x264": true, "Film.HD-TS.x264.720p.2016": true, "Film.2024.1080p.TC.x264": true,
		"Film.2024.SCR.XviD": true, "Modern.Family.S03E04.Cam.and.Mitchell.1080p.WEB-DL": false,
		"Film.2024.1080p.WEB-DL.x264-SCR": false, "Film.2007.TC.1080p.BDRip.x264": false,
		"Cam.2018.German.DL.1080p.WEB":  false,
		"Film.1993.720p.BluRay.x264-TS": false, "Film.2007.DC.TC.1080p.BluRay": false, "Film.2024.1080p.WEB-DL": false,
	} {
		if got := cinemaCopy(title); got != want {
			t.Errorf("%s: %v", title, got)
		}
	}
}

func TestDifferentLanguagesAreNotOneFile(t *testing.T) {
	entry := func(title string) streamEntry {
		release := usenetRelease{ID: title, Title: title}
		release.lastResort = lastResort(release, "Film", "en")
		return streamEntry{release: release, size: 8 << 30}
	}
	for _, test := range []struct {
		a, b string
		want int
	}{
		{"Film.2021.GERMAN.1080p.WEB-A", "Film.2021.FRENCH.1080p.WEB-A", 2},
		{"Film.2021.GERMAN.1080p.WEB-A", "Film.2021.1080p.WEB-B", 2},
		{"Film.2021.German.DL.1080p.WEB-A", "Film.2021.iTALiAN.DL.1080p.WEB-A", 2},
		{"Film.2021.1080p.WEB-A", "Film.2021.1080p.WEB-A@RFX", 1},
		{"Film.2021.NORDiC.1080p.WEB-A", "Film.2021.1080p.WEB", 1},
	} {
		if got := len(mergeSameFiles([]streamEntry{entry(test.a), entry(test.b)})); got != test.want {
			t.Errorf("%s + %s: %d cards", test.a, test.b, got)
		}
	}
}

func TestPartsAndExtrasAreNotAWholeSeason(t *testing.T) {
	entry := func(title string) streamEntry {
		return streamEntry{release: usenetRelease{Title: title, Facts: []releaseFact{{Name: "release_scope", Values: []string{"season_pack"}, State: "inferred"}}}}
	}
	for title, want := range map[string]bool{
		"Show.S04.1080p.WEB-DL": true, "Show.S04.Part.1.1080p.WEB-DL": false, "Show.S04.Vol.2.1080p.WEB-DL": false, "Show.S04.EXTRAS.1080p.BluRay": false, "Show.S04E11E12.1080p.WEB-DL": false,
	} {
		if got := preferredPack(entry(title)); got != want {
			t.Errorf("%s preferred: %v", title, got)
		}
	}
	for title, want := range map[string]string{
		"Show.S04.1080p.WEB-DL": "Hele sæsonen i én pakke", "Show.S04.Part.1.1080p.WEB-DL": "En del af sæsonen i én pakke", "Show.S04E11E12.1080p.WEB-DL": "Flere afsnit i én pakke",
	} {
		if got := friendlyPack(usenetRelease{Title: title}); got != want {
			t.Errorf("%s: %q", title, got)
		}
	}
}

func TestDanishWordsInTitles(t *testing.T) {
	for title, want := range map[string]bool{
		"Film.2021.NORDiC.1080p": true, "Film.2021.nordic.1080p": true, "Film.Nordic.2002.1080p": true, "Film Nordic (2021) 1080p": true, "Film.Dansk.(2021).1080p": true, "Film.Nordic.Retail.2021.1080p": true,
		"Nordic.Noir.1080i.HDTV": false, "Film.NORDiC.1080p": true,
		"Film.2021.DANSK.1080p": true, "Film.2021.DANSUB.1080p": true, "Film.2021.DANiSH.1080p": true,
		"Nordic.The.Rain.S01E01.1080p": false, "Dansk.Melodi.Grand.Prix.2026.1080p": false, "The.Danish.Girl.2015.1080p": false,
	} {
		if got := hasDanishSubtitleTag(title); got != want {
			t.Errorf("%s: %v", title, got)
		}
	}
}

func TestQualityTagsHDR10PAnd1080i(t *testing.T) {
	if !hasHDR10Plus(usenetRelease{Title: "Film.2021.2160p.HDR10P.x265"}) || hasHDR10Plus(usenetRelease{Title: "Film.2021.2160p.HDR10.PROPER.x265"}) {
		t.Error("HDR10P")
	}
	interlaced := qualityOrder(usenetRelease{Title: "Show.S01E01.DANiSH.1080i.HDTV.H264"})
	if interlaced.resolution < recommendedMinResolution || interlaced.resolution >= resolutionRank("1080p") {
		t.Errorf("1080i ranks %d", interlaced.resolution)
	}
}

func TestForeignDubIsNamedAndNeverAReplacement(t *testing.T) {
	for _, code := range []string{"cn", "ta"} {
		r := usenetRelease{Title: "Film.2021.2160p.BluRay", Facts: []releaseFact{{Name: "audio_languages", Values: []string{code}, State: "observed"}}}
		if !foreignDub(r, "en") || speechLabel(r) == "" {
			t.Errorf("%s: foreign=%v label=%q", code, foreignDub(r, "en"), speechLabel(r))
		}
	}
	normal := choiceInfo{target: target{Kind: "movie", IMDb: "tt1"}, year: 2021, resolution: "1080p"}
	dub := normal
	dub.lastResort = lastResortForeign
	if samePlaybackTarget(normal, dub) {
		t.Error("a foreign dub replaced a normal copy")
	}
	if !samePlaybackTarget(dub, normal) || !samePlaybackTarget(dub, dub) {
		t.Error("a chosen foreign dub has no replacement")
	}
	if stored := storeChoice(dub).choice(dub.target); stored.lastResort != lastResortForeign {
		t.Error("the mark is lost at a restart")
	}
}

func TestLibraryFileNameIsNoCinemaCopy(t *testing.T) {
	for file, want := range map[string]int{"Film (2013) - 1080i HDTV.ts": 2, "Film.1993.720p.BluRay.x264-TS.mkv": 2, "Film.2024.TS.1080p.mkv": -1} {
		card := map[string]any{"name": "1080i", "behaviorHints": map[string]any{"filename": file}}
		if got := devicePreference(card, DeviceMobile, false).picture; got != want {
			t.Errorf("%s: %d", file, got)
		}
	}
}

// The mark must reach the remembered choices of a real search: the automatic
// replacement and the preparation in advance read it there.
func TestSearchRemembersForeignAndStereoCopies(t *testing.T) {
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"releases":[{"id":"normal","title":"Film.2021.1080p.WEB-DL-A","indexer":"X"},{"id":"stereo","title":"Film.2021.3D.HSBS.1080p.BluRay-B","indexer":"X"},{"id":"dub","title":"Film.2021.GERMAN.1080p.WEB-DL-C","indexer":"X"}]}}`))
	}))
	defer mm.Close()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"movie_results":[{"id":1,"title":"Film","original_title":"Film","original_language":"en","release_date":"2021-05-01"}],"tv_results":[]}`))
	}))
	defer tmdb.Close()
	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: strings.Repeat("t", 32)}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	movie, ok := parseStreamTarget("movie", "tt2960144")
	if !ok {
		t.Fatal("target rejected")
	}
	if _, err := a.usenet.searchEntries(context.Background(), movie); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int{"normal": lastResortNone, "stereo": lastResortStereo, "dub": lastResortForeign} {
		if got := a.usenet.choice(id).lastResort; got != want {
			t.Errorf("%s remembered as %d, want %d", id, got, want)
		}
	}
	if samePlaybackTarget(a.usenet.choice("normal"), a.usenet.choice("dub")) || samePlaybackTarget(a.usenet.choice("normal"), a.usenet.choice("stereo")) {
		t.Error("a foreign or 3D copy replaces a normal one")
	}
}
