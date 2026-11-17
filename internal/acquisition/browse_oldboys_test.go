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
