package releases

import (
	"testing"
	"time"
)

func TestSeasonPackDoesNotBecomeEpisode(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Show.S01.2160p.WEB-DL.HEVC"}, time.Now())
	found := false
	for _, fact := range observation.Facts {
		if fact.Name == "release_scope" && fact.Values[0] == "season_pack" {
			found = true
		}
	}
	if !found {
		t.Fatal("season pack scope was not inferred")
	}
}

func TestInferTitleFactsRecordsCanonicalSeason(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Example.Show.S002.2160p.WEB-DL"}, time.Now())
	for _, fact := range observation.Facts {
		if fact.Name == "season_number" && len(fact.Values) == 1 && fact.Values[0] == "2" {
			return
		}
	}
	t.Fatal("expected canonical season_number=2")
}

func TestInferRangedEpisodeTitleAsSeasonPack(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Example.Show.S01E01-E10.2160p.WEB-DL"}, time.Now())
	want := map[string]string{"season_number": "1", "release_scope": "season_pack"}
	for _, fact := range observation.Facts {
		if value, exists := want[fact.Name]; exists && len(fact.Values) == 1 && fact.Values[0] == value {
			delete(want, fact.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("ranged pack facts missing: %v", want)
	}
}

func TestEpisodeEncodingTokenDoesNotBecomeSeasonPack(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Example.Show.S01E01-10bit.1080p.WEB-DL"}, time.Now())
	for _, fact := range observation.Facts {
		if fact.Name == "release_scope" && len(fact.Values) == 1 {
			if fact.Values[0] != "episode" {
				t.Fatalf("scope=%q, want episode", fact.Values[0])
			}
			return
		}
	}
	t.Fatal("episode scope was not inferred")
}

func TestInferTitleFactsRecordsEpisodeNumberForSingleEpisode(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Rivalerne.S01E04.DANiSH.1080p.WEB-DL.H.264.AAC2.0-GROUP"}, time.Unix(1, 0))
	want := map[string]string{"season_number": "1", "episode_number": "4", "release_scope": "episode"}
	for _, fact := range observation.Facts {
		if value, exists := want[fact.Name]; exists && len(fact.Values) == 1 && fact.Values[0] == value {
			delete(want, fact.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("single episode facts missing: %v", want)
	}
}

func TestInferTitleFactsDoesNotRecordEpisodeNumberForRange(t *testing.T) {
	observation := InferTitleFacts(Observation{Title: "Example.Show.S01E01-E10.2160p.WEB-DL"}, time.Unix(1, 0))
	for _, fact := range observation.Facts {
		if fact.Name == "episode_number" {
			t.Fatalf("ranged release exposed an episode number: %+v", fact)
		}
		if fact.Name == "release_scope" && len(fact.Values) == 1 && fact.Values[0] != "season_pack" {
			t.Fatalf("range scope=%q, want season_pack", fact.Values[0])
		}
	}
}

func TestTitleMatchesCanonicalPrefixAndYear(t *testing.T) {
	if !TitleMatches("Blade.Runner.2049.2017.2160p", "Blade Runner 2049") || !TitleContainsYear("Blade.Runner.2049.2017.2160p", 2017) {
		t.Fatal("canonical title and year were not recognized")
	}
	if TitleMatches("Blade Runner 1982 2160p", "Blade Runner 2049") {
		t.Fatal("different title was accepted")
	}
}

func TestInferTitleFactsRecordsBoundedAudioCodecEvidence(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"Movie.2026.2160p.Remux.TrueHD.7.1.Atmos":        "truehd_atmos",
		"Movie.2026.2160p.BluRay.DTS-HD.MA.7.1":          "dts_hd_ma",
		"Movie.2026.2160p.BluRay.DTS-HD.5.1":             "dts_hd",
		"Movie.2026.2160p.WEB-DL.DDP5.1.Atmos":           "eac3_atmos",
		"Movie.2026.1080p.WEB-DL.E-AC-3.5.1":             "eac3",
		"Movie.2026.1080p.BluRay.FLAC.2.0":               "flac",
		"Movie.2026.1080p.WEB-DL.AAC2.0":                 "aac",
		"Movie.2026.1080p.WEB-DL.Without.Audio.Metadata": "",
	}
	for title, want := range tests {
		observation := InferTitleFacts(Observation{Title: title}, time.Unix(1, 0))
		got := ""
		for _, fact := range observation.Facts {
			if fact.Name == "audio_codec" && len(fact.Values) == 1 {
				got = fact.Values[0]
			}
		}
		if got != want {
			t.Errorf("%q audio_codec=%q, want %q", title, got, want)
		}
	}
}

func TestInferTitleFactsCanonicalizesUHD(t *testing.T) {
	t.Parallel()
	observation := InferTitleFacts(Observation{Title: "Movie.2026.UHD.WEB-DL"}, time.Unix(1, 0))
	for _, fact := range observation.Facts {
		if fact.Name == "resolution" && fact.State == FactInferred && len(fact.Values) == 1 && fact.Values[0] == "2160p" {
			return
		}
	}
	t.Fatal("UHD was not inferred as canonical 2160p")
}

func TestInferTitleFactsPrefersExplicitPixelHeight(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"The Matrix 1999 4K Remaster 1080p BluRay DTS x264-Geek": "1080p",
		"Movie.2026.4K.Remaster.2160p.WEB-DL":                    "2160p",
		"Movie.2026.4K.UHD.WEB-DL":                               "2160p",
	}
	for title, want := range tests {
		observation := InferTitleFacts(Observation{Title: title}, time.Unix(1, 0))
		got := ""
		for _, fact := range observation.Facts {
			if fact.Name == "resolution" && fact.State == FactInferred && len(fact.Values) == 1 {
				got = fact.Values[0]
			}
		}
		if got != want {
			t.Errorf("%q resolution=%q, want %q", title, got, want)
		}
	}
}

func TestInferTitleFactsRecordsOnlyExplicitDanishSubtitleEvidence(t *testing.T) {
	t.Parallel()
	positive := []string{
		"Dexter.S02.Retail.DKsubs.1080p.WEB-DL",
		"NCIS.S19.DANiSH.SUBS.1080p.WEB-DL",
		"Movie.2026.da-subtitle.2160p.WEB-DL",
		"Movie.2026.dansk_undertekster.2160p.WEB-DL",
	}
	for _, title := range positive {
		observation := InferTitleFacts(Observation{Title: title}, time.Unix(1, 0))
		if !hasInferredFact(observation.Facts, "subtitle_languages", "da") {
			t.Errorf("%q did not produce inferred canonical Danish subtitle evidence", title)
		}
	}

	unknown := []string{
		"Movie.2026.DANISH.AUDIO.2160p.WEB-DL",
		"Movie.2026.MULTISUBS.2160p.WEB-DL-DANiSHBiTS",
		"Movie.2026.NORDIC.2160p.WEB-DL",
		"Movie.2026.SUBPACK.1080p.WEB-DL",
		"Movie.2026.NLSubs.1080p.WEB-DL",
	}
	for _, title := range unknown {
		observation := InferTitleFacts(Observation{Title: title}, time.Unix(1, 0))
		if hasInferredFact(observation.Facts, "subtitle_languages", "da") {
			t.Errorf("%q was incorrectly treated as Danish subtitle evidence", title)
		}
	}
}

func hasInferredFact(facts []Fact, name, value string) bool {
	for _, fact := range facts {
		if fact.Name == name && fact.State == FactInferred && len(fact.Values) == 1 && fact.Values[0] == value {
			return true
		}
	}
	return false
}

// TestTitleMatchesSceneSpellingsOfNordicTitles proves Danish titles match
// their scene release names (live example: Forraeder.Under.Kutten releases
// were rejected for "Forræder: Under kutten"), while the whole-title prefix
// rule still rejects different titles.
func TestTitleMatchesSceneSpellingsOfNordicTitles(t *testing.T) {
	t.Parallel()
	matches := []struct{ release, requested string }{
		{"Forraeder.Under.Kutten.S01E01.DANiSH.1080p.WEB-DL.H.264.AAC2.0-SHOWTiME", "Forræder: Under kutten"},
		{"Hjoerring.Revyen.2024.DANiSH.1080p.WEB", "Hjørring Revyen 2024"},
		{"Hjorring.Revyen.2024.DANiSH.1080p.WEB", "Hjørring Revyen 2024"},
		{"80.Aars.Foedselsdagen.2025.DANiSH.1080p", "80 års fødselsdagen"},
		{"80.Ars.Fodselsdagen.2025.DANiSH.1080p", "80 års fødselsdagen"},
		{"Forræder.Under.Kutten.S01E01.DANiSH.1080p", "Forræder: Under kutten"},
		{"Mikkel.Klint.Thorius.100.Maaske.2025.DANiSH", "Mikkel Klint Thorius: 100% Måske"},
		{"Dont.Look.Up.2021.1080p", "Don't Look Up"},
		{"Harold.and.Kumar.Escape.from.Guantanamo.Bay.2008.1080p", "Harold & Kumar Escape from Guantanamo Bay"},
		{"Amelie.2001.1080p", "Amélie"},
	}
	for _, test := range matches {
		if !TitleMatches(test.release, test.requested) {
			t.Fatalf("TitleMatches(%q, %q)=false, want true", test.release, test.requested)
		}
	}
	rejects := []struct{ release, requested string }{
		{"Forraeder.S01E01.DANiSH.1080p", "Forræder: Under kutten"},
		{"Forraederne.S01E01.DANiSH.1080p", "Forræder"},
		{"Hjorring.2024.DANiSH.1080p", "Hjørring Revyen 2024"},
	}
	for _, test := range rejects {
		if TitleMatches(test.release, test.requested) {
			t.Fatalf("TitleMatches(%q, %q)=true, want false", test.release, test.requested)
		}
	}
}

func TestSearchQueryTitleUsesSceneSpelling(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Forræder: Under kutten":               "Forraeder Under kutten",
		"80 års fødselsdagen":                  "80 aars foedselsdagen",
		"Mikkel Klint Thorius: 100% Måske":     "Mikkel Klint Thorius 100 Maaske",
		"Chat - En film om Rasmus Søndergaard": "Chat En film om Rasmus Soendergaard",
		"Klar Til Krig?":                       "Klar Til Krig",
		"\"That's Awesome!\": The Story":       "Thats Awesome The Story",
		"Amélie":                               "Amelie",
		"The Office":                           "The Office",
	} {
		if got := SearchQueryTitle(title); got != want {
			t.Fatalf("SearchQueryTitle(%q)=%q, want %q", title, got, want)
		}
	}
}

func TestFoldedSearchQueryTitleUsesSingleLetterFolding(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Chat - En film om Rasmus Søndergaard": "Chat En film om Rasmus Sondergaard",
		"Hjørring Revyen 2024":                 "Hjorring Revyen 2024",
		"80 års fødselsdagen":                  "80 ars fodselsdagen",
		"Forræder: Under kutten":               "Forraeder Under kutten",
		"The Office":                           "The Office",
	} {
		if got := FoldedSearchQueryTitle(title); got != want {
			t.Fatalf("FoldedSearchQueryTitle(%q)=%q, want %q", title, got, want)
		}
	}
	if !TitleMatches("Chat.En.Film.om.Rasmus.Sondergaard.2026.NORDiC.1080p.WEB-DL.H.264.DDP5.1-TWA", "Chat - En film om Rasmus Søndergaard") {
		t.Fatal("Danish title with ø did not match single-letter folded release")
	}
}

func TestInferTitleFactsReadsSeparatedEpisodeTokens(t *testing.T) {
	for _, test := range []struct{ title, scope, episode string }{
		{"Peaky.Blinders.S01.E02.REPACK.2160p.UPSCALE.BluRay.DV.HDR10.DTS-HD.MA.2.0.HEVC-RH", "episode", "2"},
		{"Show S01 E08 1080p WEB-DL", "episode", "8"},
		{"Show_S07_E02_BluRay_720p", "episode", "2"},
		{"show.s04.e30.720p.ws.bluray", "episode", "30"},
		{"Show.S04.E20-Larrys.Birthday.1080p", "episode", "20"},
		{"Show.S01.E01-E03.1080p.WEB-DL", "season_pack", ""},
		{"Show.S01.1080p.BluRay.Dts-HDMa2.0.AVC-PiR8", "season_pack", ""},
		{"Show.S01.EXTRAS.1080p", "season_pack", ""},
	} {
		t.Run(test.title, func(t *testing.T) {
			observation := InferTitleFacts(Observation{Title: test.title}, time.Unix(1, 0))
			got := map[string]string{}
			for _, fact := range observation.Facts {
				if len(fact.Values) == 1 {
					got[fact.Name] = fact.Values[0]
				}
			}
			if got["release_scope"] != test.scope || got["episode_number"] != test.episode || got["season_number"] == "" {
				t.Fatalf("scope=%q episode=%q season=%q, want scope=%q episode=%q", got["release_scope"], got["episode_number"], got["season_number"], test.scope, test.episode)
			}
		})
	}
}

// TestCanonicalResolutionFromFrameSize covers the frame sizes indexers report
// from MediaInfo, including cinema crops that keep the full width.
func TestCanonicalResolutionFromFrameSize(t *testing.T) {
	for value, want := range map[string]string{
		"1920x1080": "1080p", "1920x800 2.4:1": "1080p", "1910x804": "1080p", "1920x1040": "1080p", "1440x1080": "1080p", "2048x858": "1080p",
		"3840x2160": "2160p", "3840x1600": "2160p", "4096x2160": "2160p",
		"1280x720": "720p", "1280x532 2.41:1": "720p", "960x720": "720p",
		"720x576": "576p", "640x480": "480p", "720x480": "480p",
	} {
		if got, ok := CanonicalResolution(value); !ok || got != want {
			t.Errorf("%s -> %q %v, want %s", value, got, ok, want)
		}
	}
	for _, value := range []string{"720x404 1.78:1", "640x352", "1600x900", "720x1080", "x1080"} {
		if got, ok := CanonicalResolution(value); ok {
			t.Errorf("%s -> %q, want unknown", value, got)
		}
	}
}

func TestNarrowPartialSeasonRange(t *testing.T) {
	scope := func(observation Observation) string {
		for _, fact := range observation.Facts {
			if fact.Name == "release_scope" {
				return fact.Values[0]
			}
		}
		return ""
	}
	for _, test := range []struct {
		title string
		last  int
		want  string
	}{
		{"Show.S01E01-E02.Pilot.1080p.WEB", 10, "multi_episode"},
		{"Show.S01.E01-E03.1080p.WEB-DL", 10, "multi_episode"},
		{"Show.S01E01-E09.1080p.WEB", 10, "multi_episode"},
		{"Show.S01E01-E10.1080p.WEB", 10, "season_pack"},
		{"Show.S01E01-E03.Miniseries.1080p.WEB", 3, "season_pack"},
		{"Show.S01E01-E12.1080p.WEB", 10, "season_pack"},
		{"Show.S01E01-E02.Pilot.1080p.WEB", 0, "season_pack"},
		{"Show.S01.1080p.WEB", 10, "season_pack"},
		{"Show.S01E05.1080p.WEB", 10, "episode"},
	} {
		observation := NarrowPartialSeasonRange(InferTitleFacts(Observation{Title: test.title}, time.Unix(1, 0)), test.last)
		if got := scope(observation); got != test.want {
			t.Errorf("%s of %d episodes = %q, want %q", test.title, test.last, got, test.want)
		}
	}

	stated := Observation{Title: "Show.S01E01-E02.1080p", Facts: []Fact{{Name: "release_scope", Values: []string{"season_pack"}, State: FactObserved}}}
	if got := scope(NarrowPartialSeasonRange(stated, 10)); got != "season_pack" {
		t.Errorf("a scope the provider stated changed to %q", got)
	}
	if stated.Facts[0].Values[0] != "season_pack" {
		t.Error("the input observation was modified")
	}
}

func TestPartialEpisodeRangeIsNotASeasonPack(t *testing.T) {
	for title, want := range map[string]string{
		"Show.S03E20E21.Two.Parts.1080p.WEB": "multi_episode",
		"Show.S07E09-E11.Three.Parts.1080p":  "multi_episode",
		"Show.S01E01E02.Pilot.1080p":         "multi_episode",
		"Show.S01E01-E10.1080p.WEB":          "season_pack",
		"Show.S01.1080p.WEB":                 "season_pack",
		"Show.S01E05.1080p.WEB":              "episode",
	} {
		observation := InferTitleFacts(Observation{Title: title}, time.Unix(1, 0))
		got := ""
		for _, fact := range observation.Facts {
			if fact.Name == "release_scope" {
				got = fact.Values[0]
			}
		}
		if got != want {
			t.Errorf("%s scope=%q, want %q", title, got, want)
		}
	}
}

func TestTitleMatchesEscapedNames(t *testing.T) {
	for _, name := range []string{"Law &amp; Order S19E07 1080i", "Law.&amp;amp;.Order.S21E06.1080p", "Law.and.Order.S01E01"} {
		if !TitleMatches(name, "Law & Order") {
			t.Errorf("%s did not match", name)
		}
	}
	if TitleMatches("Law &amp; Order: Toronto S01E01", "Lawless") {
		t.Error("unrelated title matched")
	}
}

func TestDynamicRangeIsInferredFromWholeTokensOnly(t *testing.T) {
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"Example.Movie.2020.HDRip.XviD-GRP":                 "",
		"Example.Movie.2020.2160p.WEB-DL.DV.HEVC-GRP":       "dolby_vision",
		"Example.Movie.2020.2160p.WEB-DL.DoVi.HEVC-GRP":     "dolby_vision",
		"Example Movie 2020 2160p Dolby Vision WEB-DL":      "dolby_vision",
		"Example.Movie.2020.2160p.UHD.BluRay.HDR10+.x265":   "hdr10plus",
		"Example.Movie.2020.2160p.WEB-DL.HDR10Plus.HEVC":    "hdr10plus",
		"Example.Movie.2020.2160p.UHD.BluRay.HDR10.x265":    "hdr",
		"Example.Movie.2020.2160p.WEB-DL.HDR.HEVC-GRP":      "hdr",
		"Example.Movie.2020.1080p.DVDRip.x264-GRP":          "",
		"Example.Movie.2020.1080p.WEB-DL.DD5.1.H.264-DVSUX": "",
	}
	for title, want := range cases {
		observation := InferTitleFacts(Observation{Title: title}, now)
		got := ""
		for _, fact := range observation.Facts {
			if fact.Name == "dynamic_range" {
				got = fact.Values[0]
			}
		}
		if got != want {
			t.Errorf("%s: dynamic_range=%q, want %q", title, got, want)
		}
	}
}

func TestVideoCodecIsInferredIncludingDottedH264AndH265(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"Example.Movie.2020.1080p.WEB-DL.DD5.1.H.264-GRP":  "avc",
		"Example.Movie.2020.2160p.WEB-DL.DDP5.1.H.265-GRP": "hevc",
		"Example.Movie.2020.1080p.WEB-DL.x264-GRP":         "avc",
		"Example.Movie.2020.1080p.WEB-DL.H265-GRP":         "hevc",
		"Example.Movie.2020.1080p.WEB-DL.AV1-GRP":          "av1",
		"Hava1.Movie.2020.1080p.WEB-DL-GRP":                "",
	}
	for title, want := range cases {
		observation := InferTitleFacts(Observation{Title: title}, now)
		got := ""
		for _, fact := range observation.Facts {
			if fact.Name == "video_codec" {
				got = fact.Values[0]
			}
		}
		if got != want {
			t.Errorf("%s: video_codec=%q, want %q", title, got, want)
		}
	}
}
