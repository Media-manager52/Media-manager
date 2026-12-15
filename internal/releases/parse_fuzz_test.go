package releases

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

var fuzzObservedAt = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func addReleaseNameFuzzSeeds(f *testing.F) {
	for _, title := range []string{
		"",
		"A",
		"The.Matrix.1999.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.7.1.Atmos-GROUP",
		"Forraeder.Under.Kutten.S01E01.DANiSH.1080p.WEB-DL.H.264.AAC2.0-SHOWTiME",
		"Show.S01.E01-E03.1080p.WEB-DL",
		"Show.S01E01-10bit.1080p.WEB-DL",
		"The.Simpsons.S01-S37.1080p.WEB-DL",
		"Inside.Out.2.2024.DANiSH.HDR.2160p.WEB.H265-TOOSA",
		"MobLand.S01E01.NORDiC.1080p.WEB-DL.H.264-TWASERiES",
		"Movie.2024.1080p.MULTi.Dansk.Tale.AC3-GRP",
		"Movie.2024.720p.WEB-DL.DKDUB-GRP",
		"Blade.Runner.2049.2017.2160p",
		"Law.&amp;amp;.Order.S21E06.1080p",
		"Amélie.2001.1080p",
		"80.års.fødselsdagen.2025.DANiSH.1080p",
		"UFC.322.Early.Prelims.720p.WEB.H264-RBB",
		"Movie.2024.1080p.BluRay.x264.DD5.1-GRP",
		"Movie.2024.2160p.WEB-DL.DDP5.1.Atmos.HDR10Plus.HEVC",
		"Movie.2024.1080p.WEB-DL.DTS-X.7.1",
		"Movie.2024.GERMAN.DL.2160p.DV.HDR.WEB.H265-FX",
		"Movie.2020.1080p.WEB-DL.H.264",
		"Some.Show.S02E10.MULTi.1080p.WEB-DL.DDP5.1.H.264-GRP",
		"Show S01E01 1080p WEB-DL DDP2.0-MeGusta",
		"Rugrats.S09E14.German.FS.dTV.XviD",
		"Show.S01E01.1080p.WEB-DL-",
		"Show.S01E01-GRP[rarbg]",
		"Show.S01.E01-E02.Pilot.1080p.WEB",
		"Show.S999E999.1080p",
		"Show.S01E00.1080p",
		"   ",
	} {
		f.Add(title)
	}
}

func FuzzInferTitleFacts(f *testing.F) {
	addReleaseNameFuzzSeeds(f)
	f.Fuzz(func(t *testing.T, title string) {
		first := InferTitleFacts(Observation{Title: title}, fuzzObservedAt)
		second := InferTitleFacts(Observation{Title: title}, fuzzObservedAt)
		if !reflect.DeepEqual(first.Facts, second.Facts) {
			t.Fatalf("InferTitleFacts is not deterministic for %q:\n%+v\n%+v", title, first.Facts, second.Facts)
		}
		for _, fact := range first.Facts {
			if fact.Name != "season_number" && fact.Name != "episode_number" {
				continue
			}
			if len(fact.Values) == 0 {
				t.Fatalf("%s has no values for %q", fact.Name, title)
			}
			for _, value := range fact.Values {
				number, err := strconv.Atoi(value)
				if err != nil || number < 0 {
					t.Fatalf("%s=%q is not a non-negative integer for %q", fact.Name, value, title)
				}
			}
		}
	})
}

func FuzzReleaseNameParsers(f *testing.F) {
	addReleaseNameFuzzSeeds(f)
	f.Fuzz(func(t *testing.T, title string) {
		group := ReleaseGroup(title)
		if group != ReleaseGroup(title) {
			t.Fatalf("ReleaseGroup is not deterministic for %q", title)
		}
		if group != strings.ToLower(group) {
			t.Fatalf("ReleaseGroup(%q)=%q is not lowercase", title, group)
		}

		query := SearchQueryTitle(title)
		if query != SearchQueryTitle(title) {
			t.Fatalf("SearchQueryTitle is not deterministic for %q", title)
		}
		if strings.TrimSpace(query) != query {
			t.Fatalf("SearchQueryTitle(%q) has surrounding whitespace", title)
		}

		spellings := TitleSpellings(title)
		if !reflect.DeepEqual(spellings, TitleSpellings(title)) {
			t.Fatalf("TitleSpellings is not deterministic for %q", title)
		}

		matches := TitleMatches(title, title)
		if matches != TitleMatches(title, title) {
			t.Fatalf("TitleMatches is not deterministic for %q", title)
		}
		multi := MultiEpisodeRelease(title)
		if multi != MultiEpisodeRelease(title) {
			t.Fatalf("MultiEpisodeRelease is not deterministic for %q", title)
		}
		rangeEnds := RangeEndsBeforeEpisode(title, 12)
		if rangeEnds != RangeEndsBeforeEpisode(title, 12) {
			t.Fatalf("RangeEndsBeforeEpisode is not deterministic for %q", title)
		}
		yearConflict := ConflictingMovieYear(title, 2024, []string{"Example Show", "Example"})
		if yearConflict != ConflictingMovieYear(title, 2024, []string{"Example Show", "Example"}) {
			t.Fatalf("ConflictingMovieYear is not deterministic for %q", title)
		}
		tagged := DanishTaggedSeriesRelease(title, "Example Show")
		if tagged != DanishTaggedSeriesRelease(title, "Example Show") {
			t.Fatalf("DanishTaggedSeriesRelease is not deterministic for %q", title)
		}
		if resolution, ok := CanonicalResolution(title); ok && resolution == "" {
			t.Fatalf("CanonicalResolution(%q) returned an empty accepted resolution", title)
		}
		if year := TitleContainsYear(title, 2024); year != TitleContainsYear(title, 2024) {
			t.Fatalf("TitleContainsYear is not deterministic for %q", title)
		}

		for _, spelling := range spellings {
			_ = TitleMatches(title, spelling)
			_ = SearchQueryTitle(spelling)
		}
	})
}

func FuzzClassifyPackageFiles(f *testing.F) {
	for _, subject := range []string{
		"Movie.2024.1080p.WEB-DL.mkv",
		"Movie.2024.1080p.WEB-DL.mp4",
		"Release.part01.rar",
		"Release.rar",
		"Release.r00",
		"Release.7z",
		"Release.zip",
		"Movie.ISO",
		"obfuscated-name",
		"",
	} {
		f.Add(subject)
	}
	f.Fuzz(func(t *testing.T, subject string) {
		first := ClassifyPackageFiles([]string{subject})
		second := ClassifyPackageFiles([]string{subject})
		if first != second {
			t.Fatalf("ClassifyPackageFiles is not deterministic for %q: %+v vs %+v", subject, first, second)
		}
		switch first.Kind {
		case PackagePlayable, PackageUnsupported, PackageUnknown, PackageStreamableArchive:
		default:
			t.Fatalf("ClassifyPackageFiles(%q) returned unknown package kind %q", subject, first.Kind)
		}
	})
}
