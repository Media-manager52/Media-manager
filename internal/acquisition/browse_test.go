package acquisition

import (
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
	"testing"
	"time"
)

func TestBrowseExactMovieAndEpisode(t *testing.T) {
	year := uint16(2020)
	for _, tc := range []struct {
		title, kind     string
		season, episode uint16
		want            bool
	}{
		{"Example.2020.1080p.WEB-DL", "movie", 0, 0, true},
		{"Example.1990.1080p.WEB-DL", "movie", 0, 0, false},
		{"Different.2020.1080p", "movie", 0, 0, false},
		{"Example.2020.S01E02.1080p", "series", 1, 2, true},
		{"Example.2020.S01E03.1080p", "series", 1, 2, false},
		{"Example.2020.S02.1080p", "series", 1, 2, false},
		{"Example.2020.S01.1080p", "series", 1, 2, true},
		{"Example.2020.S01.E02.1080p", "series", 1, 2, true},
		{"Example.2020.S01.E03.1080p", "series", 1, 2, false},
		{"Example 2020 S01 E05 1080p", "series", 1, 2, false},
	} {
		t.Run(tc.title, func(t *testing.T) {
			o := releases.InferTitleFacts(releases.Observation{Title: tc.title}, time.Now())
			media := catalog.MediaItem{Kind: catalog.MediaKind(tc.kind), Title: "Example", Year: &year}
			in := BrowseInput{Kind: media.Kind, Season: tc.season, Episode: tc.episode}
			if got := browseMatches(o, media, in); got != tc.want {
				t.Fatalf("match=%v want=%v facts=%+v", got, tc.want, o.Facts)
			}
		})
	}
}

// Uploads with two or more episodes state their numbers in the name; the
// single number an indexer gives them is arbitrary.
func TestBrowseMatchesEpisodesNamedTogether(t *testing.T) {
	year := uint16(2020)
	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: "Example", Year: &year}
	for _, tc := range []struct {
		title    string
		provider string
		episode  uint16
		want     bool
	}{
		{"Example.2020.S01E11E12.1080p", "E11E12", 12, true},
		{"Example.2020.S01E11E12.1080p", "11", 12, true},
		{"Example.2020.S01E11E12.1080p", "11", 13, false},
		{"Example.2020.S01E17-E18.1080p", "", 18, true},
		{"Example.2020.S01E01-E08.1080p", "", 5, true},
		{"Example.2020.S01E01-E08.1080p", "", 9, false},
		{"Example.2020.S02E11E12.1080p", "", 12, false},
		{"Example.2020.S01.Specials.S00E01E02.1080p", "", 2, false},
		{"Example.2020.S01E04-30.Days.1080p", "4", 4, true},
		{"Example.2020.S01E04-30.Days.1080p", "4", 9, false},
		{"Example.2020.S01.EXTRAS.1080p", "", 1, false},
		{"Example.2020.S01.Part.1.1080p", "", 1, true},
	} {
		o := releases.Observation{Title: tc.title}
		if tc.provider != "" {
			o.Facts = []releases.Fact{{Name: "episode", Values: []string{tc.provider}, State: releases.FactObserved}}
		}
		if got := browseMatches(releases.InferTitleFacts(o, time.Now()), media, BrowseInput{Kind: media.Kind, Season: 1, Episode: tc.episode}); got != tc.want {
			t.Errorf("%s (indexer says %q) episode %d: %v", tc.title, tc.provider, tc.episode, got)
		}
	}
}

func TestBrowseKeepsAnotherFilmWithTheSameFirstWordOut(t *testing.T) {
	year := uint16(2017)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "Logan", Year: &year,
		Identities: []catalog.ExternalIdentity{{Namespace: "imdb", Value: "tt3315342", State: catalog.IdentityVerified}}}
	id := func(value string) []releases.Fact {
		return []releases.Fact{{Name: "imdb_id", Values: []string{value}, State: releases.FactObserved}}
	}
	for _, tc := range []struct {
		title string
		facts []releases.Fact
		want  bool
	}{
		{"Logan.2017.1080p.BluRay", nil, true},
		{"Logan.Lucky.2017.1080p.BluRay", nil, false},
		{"Logan.The.Wolverine.2017.German.DL.1080p", id("3315342"), true},
		{"Logan.2017.1080p.BluRay", id("5439796"), false},
		{"Logan.Trilogy.1080p.BluRay", id("3315342"), false},
	} {
		o := releases.InferTitleFacts(releases.Observation{Title: tc.title, Facts: tc.facts}, time.Now())
		if got := browseMatches(o, media, BrowseInput{Kind: media.Kind}); got != tc.want {
			t.Errorf("%s: %v", tc.title, got)
		}
	}
}

func TestPlayerTitlesOnlyAddNames(t *testing.T) {
	year := uint16(2020)
	media := withPlayerTitles(catalog.MediaItem{Kind: catalog.KindMovie, Title: "Druk", Year: &year}, BrowseInput{EnglishTitle: "Another Round", DanishTitle: "Druk"})
	if got := media.SavedTitles(); media.Title != "Druk" || len(media.Metadata.Aliases) != 1 || got[len(got)-1] != "Another Round" {
		t.Fatalf("titles %q", got)
	}
	for title, want := range map[string]bool{"Another.Round.2020.1080p": true, "Druk.2020.DANiSH": true, "Another.Round.2011.1080p": false} {
		o := releases.InferTitleFacts(releases.Observation{Title: title}, time.Now())
		if got := browseMatches(o, media, BrowseInput{Kind: media.Kind}); got != want {
			t.Errorf("%s: %v", title, got)
		}
	}
	// The saved item is shared; its own names must not change.
	saved := catalog.MediaItem{Title: "Moana", Metadata: &catalog.MediaMetadata{Aliases: []catalog.MetadataAlias{{Name: "Oceania", Source: "tmdb"}}}}
	if withPlayerTitles(saved, BrowseInput{DanishTitle: "Vaiana"}); len(saved.Metadata.Aliases) != 1 {
		t.Fatal("the saved title was changed")
	}
}

func TestBrowseSubtitleRankingDoesNotUseAudioOrNordic(t *testing.T) {
	for _, name := range []string{"audio_languages", "audio_language_hints"} {
		if browseRank([]releases.Fact{{Name: name, Values: []string{"da"}, State: releases.FactObserved}}) != 0 {
			t.Fatal("audio ranked as subtitles")
		}
	}
	reported := browseRank([]releases.Fact{{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactObserved}})
	inferred := browseRank([]releases.Fact{{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactInferred}})
	if reported <= inferred || inferred <= 0 {
		t.Fatal("subtitle provenance not ranked")
	}
}
func TestBrowseInputRejectsAmbiguousScope(t *testing.T) {
	base := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt123", Title: "Example", Year: 2020}
	if !base.Valid() {
		t.Fatal("valid movie rejected")
	}
	base.Episode = 1
	if base.Valid() {
		t.Fatal("movie episode accepted")
	}
	base.Kind = catalog.KindSeries
	if base.Valid() {
		t.Fatal("seasonless episode accepted")
	}
	base.Season = 1
	if !base.Valid() {
		t.Fatal("valid episode rejected")
	}
}

func TestBrowseInputAcceptsTMDBWithoutIMDb(t *testing.T) {
	in := BrowseInput{Kind: catalog.KindSeries, TMDB: 241554, Title: "Ny dansk serie", Year: 2026, Season: 1, Episode: 2}
	if !in.Valid() {
		t.Fatal("TMDB-only episode rejected")
	}
	ids := in.identities()
	if len(ids) != 1 || ids[0].Namespace != "tmdb" || ids[0].Value != "241554" || ids[0].State != catalog.IdentityVerified {
		t.Fatalf("identities=%+v", ids)
	}
	if in.identityKey() != "tmdb:241554" {
		t.Fatalf("key=%s", in.identityKey())
	}
	withIMDb := in
	withIMDb.IMDb = "tt1234567"
	if !withIMDb.Valid() || withIMDb.identities()[0].Namespace != "imdb" || withIMDb.identityKey() != "tt1234567" {
		t.Fatal("IMDb id must take precedence over TMDB")
	}
	for _, bad := range []BrowseInput{
		{Kind: catalog.KindMovie, Title: "No id", Year: 2026},
		{Kind: catalog.KindMovie, IMDb: "nope", TMDB: 5, Title: "Bad imdb", Year: 2026},
		{Kind: catalog.KindMovie, TMDB: 2_000_000_000, Title: "Too large", Year: 2026},
	} {
		if bad.Valid() {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestSelectEnrichmentIndexSkipsSubtitledAndCachedCandidates(t *testing.T) {
	t.Parallel()
	year := uint16(2020)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "Example", Year: &year}
	in := BrowseInput{Kind: catalog.KindMovie, Title: "Example", Year: 2020}
	now := time.Unix(1000, 0)
	service := &BrowseService{detailCache: map[string]detailBrowseCache{}}
	observations := []releases.Observation{
		{NativeGUID: "subtitled", Title: "Example.2020.2160p.WEB-DL", Facts: []releases.Fact{{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactObserved}}},
		{NativeGUID: "cached", Title: "Example.2020.2160p.WEB-DL"},
		{NativeGUID: "lower", Title: "Example.2020.720p.WEB-DL"},
		{NativeGUID: "best", Title: "Example.2020.1080p.WEB-DL"},
	}
	service.detailCache["provider|cached"] = detailBrowseCache{until: now.Add(time.Hour)}
	index, ok := service.selectEnrichmentIndex(observations, media, in, "provider", now)
	if !ok || index != 3 {
		t.Fatalf("index=%d ok=%v, want the best-ranked uncached candidate without subtitles (3)", index, ok)
	}
	// Every candidate already has subtitles: no request should be made.
	for i := range observations {
		observations[i].Facts = []releases.Fact{{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactObserved}}
	}
	if _, ok := service.selectEnrichmentIndex(observations, media, in, "provider", now); ok {
		t.Fatal("a provider whose candidates already have subtitles must not be enriched again")
	}
}
