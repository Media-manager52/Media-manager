package stremio

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCatalogFiltersUseLibraryMetadata(t *testing.T) {
	time := 2020
	rating := 7.5
	votes := 1000
	item := mediaItem{Kind: "movie", Title: "Test Film", Year: 2020, Metadata: &mediaMetadata{
		Genres:           []string{"Crime", "Drama"},
		Countries:        []string{"DK"},
		OriginalLanguage: "da",
		Ratings:          []metadataRating{{Source: "imdb", Value: 8.2, Votes: 5000}},
	}}
	cases := []struct {
		name   string
		filter catalogFilter
		want   bool
	}{
		{"country alias", catalogFilter{CountriesAny: []string{"Denmark"}}, true},
		{"danish language", catalogFilter{OriginalLanguageAny: []string{"da"}}, true},
		{"genre alias", catalogFilter{GenresAny: []string{"Kriminalitet"}}, true},
		{"year range", catalogFilter{YearMin: &time}, true},
		{"rating and votes", catalogFilter{RatingMin: &rating, VotesMin: &votes}, true},
		{"wrong genre", catalogFilter{GenresAny: []string{"Comedy"}}, false},
		{"future year", catalogFilter{YearMin: intPtr(2021)}, false},
		{"missing rating fails closed", catalogFilter{RatingMin: &rating}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.filter.Matches(item)
			if tc.name == "missing rating fails closed" {
				got = tc.filter.Matches(mediaItem{Kind: "movie", Title: "No metadata", Year: 2020})
			}
			if got != tc.want {
				t.Fatalf("Matches()=%v want %v", got, tc.want)
			}
		})
	}
}

func TestCatalogConfigLoadsPrefixesAndHidesDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalogs.json")
	body := `{"libraries":[{"id":"danish","name":"Danske film","type":"movie","match":{"countries_any":["DK"]},"rows":[{"id":"one","name":"Nye film","limit":30},{"id":"two","name":"Skjult","enabled":false},{"id":"three","name":"Krimi","match":{"genres_any":["Crime"]},"sort":"rating_desc"}]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	// Two rows plus the library's search-only catalog.
	if len(set.defs) != 3 {
		t.Fatalf("defs=%d want 3", len(set.defs))
	}
	if set.defs[0].Name != "Danske film · Nye film" || set.defs[0].Limit != 30 || set.defs[0].Sort != "" {
		t.Fatalf("first definition=%+v", set.defs[0])
	}
	if set.defs[1].Sort != "rating_desc" {
		t.Fatalf("second definition=%+v", set.defs[1])
	}
	if _, ok := set.Lookup("two"); ok {
		t.Fatal("disabled catalog was exposed")
	}
	if len(set.Manifest(nil)) != 3 {
		t.Fatal("manifest did not include both enabled catalogs and the library search")
	}
}

// Nuvio puts every catalog on its front page unless the manifest says
// otherwise, and searches every catalog that accepts search.
func TestCatalogManifestKeepsLibraryRowsOffTheFrontPage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalogs.json")
	body := `{"libraries":[{"id":"danish","name":"Danske film","type":"movie","rows":[{"id":"new","name":"Nye danske film","home":true},{"id":"comedy","name":"Komedier"}]},{"id":"kids","name":"Børnefilm","type":"movie","rows":[{"id":"kids-new","name":"Nye børnefilm"}]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, entry := range set.Manifest(nil) {
		byID[entry["id"].(string)] = entry
	}
	if home := byID["new"]; home["showInHome"] != true || home["type"] != "Danske film" || home["name"] != "Nye danske film" {
		t.Fatalf("home row=%v", home)
	}
	if row := byID["comedy"]; row["showInHome"] != false || row["name"] != "Komedier" {
		t.Fatalf("library row=%v", row)
	}
	for id, entry := range byID {
		for _, extra := range entry["extra"].([]map[string]any) {
			if extra["name"] == "search" && (extra["isRequired"] != true || id != "danish-search" && id != "kids-search") {
				t.Fatalf("%s accepts search: %v", id, entry)
			}
		}
	}
	if search := byID["danish-search"]; search["name"] != "Danske film" {
		t.Fatalf("library search=%v", search)
	}
	libraries := set.Libraries()
	if len(libraries) != 2 || libraries[0].Name != "Danske film" || len(libraries[0].Rows) != 2 || libraries[1].Rows[0] != "kids-new" {
		t.Fatalf("libraries=%+v", libraries)
	}
}

// An app that ignores showInHome lists every entry of the manifest, so a row
// listed under both its library and its media type shows up twice there.
func TestBuiltinManifestListsEachCatalogOnce(t *testing.T) {
	origNow := catalogNow
	t.Cleanup(func() { catalogNow = origNow })
	catalogNow = func() time.Time { return time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC) }
	for _, name := range []string{"catalogs.json", "catalogs-kids.json"} {
		set, err := loadCatalogSet(filepath.Join("..", "..", "deploy", "stremio", "config", name))
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		home := 0
		for _, entry := range set.Manifest(nil) {
			id := entry["id"].(string)
			if seen[id] {
				t.Errorf("%s lists %q twice", name, id)
			}
			seen[id] = true
			if entry["showInHome"] == true {
				home++
			}
		}
		if home == 0 || home > siloCuratedRows {
			t.Errorf("%s puts %d rows on the front page, want 1 to %d", name, home, siloCuratedRows)
		}
	}
}

func TestCatalogRowPrefixOverrideAvoidsDoubleNames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "catalogs.json")
	body := `{"libraries":[{"id":"danish","name":"Danske film","type":"movie","prefix":true,"rows":[
		{"id":"new","name":"Nye danske film","prefix":false,"home":true},
		{"id":"crime","name":"Krimi og mystik","home":true}
	]}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := set.byID["new"].Name; got != "Nye danske film" {
		t.Fatalf("row with prefix=false got %q, want %q", got, "Nye danske film")
	}
	if got := set.byID["crime"].Name; got != "Danske film · Krimi og mystik" {
		t.Fatalf("row inheriting library prefix got %q, want %q", got, "Danske film · Krimi og mystik")
	}
}

func TestSortCatalogYearDescPrefersPopularWithinSameYear(t *testing.T) {
	items := []mediaItem{
		{Title: "Aphaca", Year: 2026, Metadata: &mediaMetadata{Ratings: []metadataRating{{Source: "imdb", Value: 7.0, Votes: 20}}}},
		{Title: "Klassefesten 4", Year: 2026, Metadata: &mediaMetadata{Ratings: []metadataRating{{Source: "imdb", Value: 6.5, Votes: 4200}}}},
		{Title: "Ældre hit", Year: 2025, Metadata: &mediaMetadata{Ratings: []metadataRating{{Source: "imdb", Value: 8.1, Votes: 9000}}}},
	}
	sortCatalog(items, "year_desc")
	if items[0].Title != "Klassefesten 4" || items[1].Title != "Aphaca" || items[2].Title != "Ældre hit" {
		t.Fatalf("unexpected year_desc order: %s, %s, %s", items[0].Title, items[1].Title, items[2].Title)
	}
}

func intPtr(value int) *int { return &value }
