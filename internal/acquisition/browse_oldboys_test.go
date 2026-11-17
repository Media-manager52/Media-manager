package acquisition

import (
	"testing"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestOldBoysBrowseRequestUsesDanishSceneScope(t *testing.T) {
	series := oldBoysBrowseRequest(BrowseInput{Kind: catalog.KindSeries, Title: "SEAL Team", Year: 2017, Season: 1, Episode: 1})
	if series.Name != "SEAL Team" || series.Category != 2 || series.Page != 1 {
		t.Fatalf("series request = %+v", series)
	}
	movie := oldBoysBrowseRequest(BrowseInput{Kind: catalog.KindMovie, Title: "The Matrix", Year: 1999})
	if movie.Name != "The Matrix" || movie.Category != 1 || movie.Page != 1 {
		t.Fatalf("movie request = %+v", movie)
	}
}

func TestOldBoysBrowsePrefersSavedOriginalTitle(t *testing.T) {
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt1095403", Title: "Father of Four: Home Field Advantage", Year: 2008}
	media := catalog.MediaItem{Title: in.Title, Metadata: &catalog.MediaMetadata{OriginalTitle: "Far til fire - på hjemmebane", OriginalLanguage: "da"}}
	resolved := oldBoysBrowseInput(in, media)
	request := oldBoysBrowseRequest(resolved)
	if request.Name != releases.SearchQueryTitle(media.Metadata.OriginalTitle) || resolved.IMDb != in.IMDb || resolved.Year != in.Year {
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
