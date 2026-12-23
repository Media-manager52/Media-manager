package newznab

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

// An indexer that cannot identify an upload sends zeros; that must read as
// "unknown", not as another title.
func TestNormalizeFactsDropsFillerIDs(t *testing.T) {
	facts := normalizeFacts([]releases.RawField{
		{Name: "tvdbid", Value: "0"}, {Name: "imdb", Value: "0000000"}, {Name: "imdbid", Value: "tt0000000"},
		{Name: "tmdbid", Value: "1399"}, {Name: "season", Value: "0"},
	}, time.Unix(1, 0))
	got := map[string]string{}
	for _, fact := range facts {
		got[fact.Name] = fact.Values[0]
	}
	if _, ok := got["tvdb_id"]; ok {
		t.Error("tvdbid 0 kept")
	}
	if _, ok := got["imdb_id"]; ok {
		t.Error("imdb 0000000 kept")
	}
	if got["tmdb_id"] != "1399" || got["season_number"] != "0" {
		t.Errorf("other values changed: %v", got)
	}
}
