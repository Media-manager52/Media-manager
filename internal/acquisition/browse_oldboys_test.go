package acquisition

import (
	"testing"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestOldBoysBrowseRequestUsesDanishSceneScope(t *testing.T) {
	series := oldBoysBrowseRequest(BrowseInput{Kind: catalog.KindSeries, Title: "SEAL Team", Year: 2017, Season: 1, Episode: 1})
	if series.Name != "SEAL Team" || series.Category != 2 || series.Page != 1 {
		t.Fatalf("series request = %+v", series)
	}
	movie := oldBoysBrowseRequest(BrowseInput{Kind: catalog.KindMovie, Title: "The Matrix", Year: 1999})
	if movie.Name != "The Matrix 1999" || movie.Category != 1 || movie.Page != 1 {
		t.Fatalf("movie request = %+v", movie)
	}
	if request := oldBoysBrowseRequest(BrowseInput{Kind: catalog.KindMovie, Title: "The Matrix"}); request.Name != "The Matrix" {
		t.Fatalf("without a year: %+v", request)
	}
}

// TestOldBoysIsNeverAskedForSports pins that OldBoys serves films and TV
// series only: no sports event, under the requested or a saved title.
func TestOldBoysIsNeverAskedForSports(t *testing.T) {
	year := uint16(2024)
	for _, test := range []struct {
		in    BrowseInput
		saved string
	}{
		{BrowseInput{Kind: catalog.KindMovie, Title: "UFC 300", Year: 2024}, ""},
		{BrowseInput{Kind: catalog.KindMovie, Title: "WWE WrestleMania 41", Year: 2025}, ""},
		{BrowseInput{Kind: catalog.KindMovie, Title: "UFC Fight Night", Year: 2026, Event: "ufc:2026-11-21"}, ""},
		{BrowseInput{Kind: catalog.KindSeries, Title: "WWE Raw", Season: 2025, Episode: 1}, ""},
		{BrowseInput{Kind: catalog.KindMovie, Title: "WrestleMania 42", Year: 2026}, ""},
		{BrowseInput{Kind: catalog.KindMovie, Title: "Fight Night 100", Year: 2024}, "UFC Fight Night 100"},
	} {
		media := catalog.MediaItem{Kind: test.in.Kind, Title: test.in.Title, Year: &year}
		if test.saved != "" {
			media.Title = test.saved
		}
		if !oldBoysSportsEvent(test.in, media) {
			t.Errorf("%+v (saved %q) would ask OldBoys", test.in, test.saved)
		}
	}
	for _, title := range []string{"Frozen", "Fight Club", "Raw", "Badehotellet"} {
		in := BrowseInput{Kind: catalog.KindMovie, Title: title, Year: 2013}
		if oldBoysSportsEvent(in, catalog.MediaItem{Kind: in.Kind, Title: title}) {
			t.Errorf("%q was taken for a sports event", title)
		}
	}
}

func TestOldBoysBrowseSearchesTheSavedYear(t *testing.T) {
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt2294629", Title: "Frozen", Year: 2014}
	saved := uint16(2013)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "Frozen", Year: &saved}
	if request := oldBoysBrowseRequest(oldBoysBrowseInput(in, media)); request.Name != "Frozen 2013" {
		t.Fatalf("request = %+v, want the saved year that browseMatches checks", request)
	}
	if in.Year != 2014 {
		t.Fatal("provider-specific search changed the shared browse input")
	}
	// A saved film without a year has no year check: title only.
	media.Year = nil
	if request := oldBoysBrowseRequest(oldBoysBrowseInput(in, media)); request.Name != "Frozen" {
		t.Fatalf("request = %+v, want the title only for a saved film without a year", request)
	}
}

func TestOldBoysBrowsePrefersSavedOriginalTitle(t *testing.T) {
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt1095403", Title: "Father of Four: Home Field Advantage", Year: 2008}
	media := catalog.MediaItem{Title: in.Title, Metadata: &catalog.MediaMetadata{OriginalTitle: "Far til fire - på hjemmebane", OriginalLanguage: "da"}}
	resolved := oldBoysBrowseInput(in, media)
	request := oldBoysBrowseRequest(resolved)
	if request.Name != releases.SearchQueryTitle(media.Metadata.OriginalTitle)+" 2008" || resolved.IMDb != in.IMDb || resolved.Year != in.Year {
		t.Fatalf("translated catalog title lost its original-title search: %+v %+v", resolved, request)
	}
	if in.Title != "Father of Four: Home Field Advantage" {
		t.Fatal("provider-specific search changed the shared browse/cache identity")
	}
	for _, missing := range []*catalog.MediaMetadata{nil, {}, {OriginalTitle: "  "}} {
		media.Metadata = missing
		if fallback := oldBoysBrowseInput(in, media); fallback != in {
			t.Fatalf("missing original title changed the client search: %+v", fallback)
		}
	}
}

func TestOldBoysBrowseMatchesExactEpisode(t *testing.T) {
	media := catalog.MediaItem{Title: "SEAL Team"}
	in := BrowseInput{Kind: catalog.KindSeries, Season: 1, Episode: 1}
	observation := releases.Observation{ParseVersion: "oldboys-v1", Title: "SEAL Team S01E01 NORDiC 720p WEB-DL DANiSH"}
	if !oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("matching OldBoys episode was rejected")
	}
	observation.Title = "SEAL Team S01 NORDiC 720p WEB-DL"
	if !oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("matching season pack was rejected")
	}
	observation.Title = "SEAL Team S02 NORDiC 720p WEB-DL"
	if oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("wrong season pack was accepted")
	}
	observation.Title = "SEAL Team S01E02 NORDiC 720p WEB-DL DANiSH"
	if oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("wrong episode was accepted")
	}
	observation.Title = "SEAL Team S01.E02 NORDiC 720p WEB-DL DANiSH"
	if oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("wrong episode with a separated tag was accepted as a pack")
	}
	observation.Title = "SEAL Team S01 E01 NORDiC 720p WEB-DL DANiSH"
	if !oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("matching episode with a separated tag was rejected")
	}
	observation.Title = "Another Show S01E01 NORDiC 720p WEB-DL DANiSH"
	if oldBoysBrowseMatches(observation, media, in) {
		t.Fatal("unrelated title was accepted")
	}
}

func TestOldBoysMovieBrowseRejectsAnotherFilmWithTheSameName(t *testing.T) {
	year := uint16(2026)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "The Cat in the Hat", Year: &year, Identities: []catalog.ExternalIdentity{{Namespace: "imdb", Value: "tt2321555", State: catalog.IdentityVerified}}}
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt2321555", Title: media.Title, Year: year}
	for _, test := range []struct {
		name, title string
		facts       []releases.Fact
		want        bool
	}{
		{name: "correct film", title: "The.Cat.in.the.Hat.2026.NORDiC.1080p.WEB-DL", want: true},
		{name: "2003 Danish release", title: "The.Cat.in.the.Hat.2003.DANiSH.1080p.AMZN.WEB-DL.DDP5.1.H.264-GRANiTEN"},
		{name: "2003 Nordic release", title: "The.Cat.In.The.Hat.2003.NORDiC.1080p.WEB-DL.H.264.DDP2.0-PiTBULL"},
		{name: "missing year without an id", title: "The.Cat.in.the.Hat.NORDiC.1080p.WEB-DL"},
		{name: "wrong year with a misleading matching id", title: "The.Cat.in.the.Hat.2003.NORDiC.1080p.WEB-DL", facts: []releases.Fact{{Name: "imdb_id", State: releases.FactObserved, Values: []string{"tt2321555"}}}},
		{name: "wrong id with a matching year", title: "The.Cat.in.the.Hat.2026.NORDiC.1080p.WEB-DL", facts: []releases.Fact{{Name: "imdb_id", State: releases.FactObserved, Values: []string{"tt0312528"}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			observation := releases.Observation{ParseVersion: "oldboys-v1", Title: test.title, Facts: test.facts}
			if got := oldBoysBrowseMatches(observation, media, in); got != test.want {
				t.Fatalf("movie match=%v want=%v", got, test.want)
			}
		})
	}
	// These exact same releases remain valid for the actual 2003 film.
	year = 2003
	media.Identities[0].Value = "tt0312528"
	in.IMDb, in.Year = "tt0312528", year
	if !oldBoysBrowseMatches(releases.Observation{ParseVersion: "oldboys-v1", Title: "The.Cat.in.the.Hat.2003.DANiSH.1080p.WEB-DL"}, media, in) {
		t.Fatal("fix hid the 2003 film under its own identity")
	}
}

// Two episodes in one upload answer both, and only as far as the name says.
func TestOldBoysMatchesEpisodesNamedTogether(t *testing.T) {
	media := catalog.MediaItem{Kind: catalog.KindSeries, Title: "Badehotellet"}
	for _, test := range []struct {
		title   string
		episode uint16
		want    string
	}{
		{"Badehotellet.S09E01E02.DANiSH.1080p.WEB-DL", 2, "match"},
		{"Badehotellet.S09E07-E08.DANiSH.1080p.WEB-DL", 8, "match"},
		{"Badehotellet.S09E07-E08.DANiSH.1080p.WEB-DL", 6, "episode"},
		{"Badehotellet.S08E01E02.DANiSH.1080p.WEB-DL", 2, "season"},
		{"Badehotellet.Special.S09E01E02.DANiSH.1080p.WEB-DL", 2, "title"},
		{"Badehotellet.S09.EXTRAS.DANiSH.1080p.WEB-DL", 2, "scope"},
		{"Badehotellet.S09.DANiSH.1080p.WEB-DL", 2, "match"},
	} {
		o := releases.Observation{ParseVersion: "oldboys-v1", Title: test.title}
		if got := oldBoysSeriesVerdict(o, media, BrowseInput{Kind: media.Kind, Season: 9, Episode: test.episode}, packs.EpisodeNumbering{}); got != test.want {
			t.Errorf("%s episode %d: %s", test.title, test.episode, got)
		}
	}
}
