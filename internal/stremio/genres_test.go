package stremio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// newDiscoverAddon serves a two-library snapshot: a movie library with a
// home row and a series library.
func newDiscoverAddon(t *testing.T) *httptest.Server {
	t.Helper()
	smallRows(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"danish-movies","name":"Danske film","type":"movie","rows":[{"id":"dk-new","name":"Nye danske film","home":true,"prefix":false},{"id":"dk-all","name":"Alle A–Å"}]},
		{"id":"danish-series","name":"Danske serier","type":"series","rows":[{"id":"dks-all","name":"Alle A–Å"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"dk-new":[{"id":"tt1","type":"movie","name":"Druk","genres":["Drama","Comedy"]},{"id":"tt2","type":"movie","name":"Retfærdighedens ryttere","genres":["Action","Comedy","Drama"]}],
		"dk-all":[{"id":"tt1","type":"movie","name":"Druk","genres":["Drama","Comedy"]},{"id":"tt3","type":"movie","name":"Vildheks","genres":["Horror","Fantasy"]},{"id":"tt4","type":"movie","name":"Lille sommerfugl","genres":["Horror","Komedie"]},{"id":"tt5","type":"movie","name":"Klovn","genres":["Comedy"]}],
		"dks-all":[{"id":"tt9","type":"series","name":"Borgen","genres":["Drama"]},{"id":"tt8","type":"series","name":"Ørnen","genres":["Crime","Drama","Mystery"]},{"id":"tt7","type":"series","name":"Forbrydelsen","genres":["Crime","Mystery"]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}, nil, cinemeta{})
	server := httptest.NewServer(a.routes())
	t.Cleanup(server.Close)
	return server
}

func TestManifestListsEachLibraryAsItsOwnTypeWithDanishGenres(t *testing.T) {
	server := newDiscoverAddon(t)
	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	var manifest struct {
		Catalogs []struct {
			Type       string           `json:"type"`
			ID         string           `json:"id"`
			Name       string           `json:"name"`
			ShowInHome *bool            `json:"showInHome"`
			Extra      []map[string]any `json:"extra"`
		} `json:"catalogs"`
	}
	if err := json.Unmarshal([]byte(body), &manifest); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	genres := map[string][]any{}
	for _, c := range manifest.Catalogs {
		home := c.ShowInHome != nil && *c.ShowInHome
		got = append(got, c.Type+"/"+c.ID+"/"+c.Name+map[bool]string{true: "/home"}[home])
		for _, extra := range c.Extra {
			if extra["name"] == "genre" {
				options, _ := extra["options"].([]any)
				genres[c.Type+"/"+c.ID] = options
			}
		}
	}
	// Shelves first in config order (short names, off the home screen), then
	// the home row again under its media type, then the search catalogs.
	want := []string{
		"Danske film/dk-new/Nye danske film",
		"Danske film/dk-all/Alle A–Å",
		"Danske serier/dks-all/Alle A–Å",
		"movie/dk-new/Nye danske film/home",
		"movie/danish-movies-search/Danske film",
		"series/danish-series-search/Danske serier",
	}
	if strings.Join(got[:len(want)], "|") != strings.Join(want, "|") {
		t.Fatalf("catalogs=\n%s", strings.Join(got, "\n"))
	}
	// Danish labels, only genres with two or more titles, æøå last.
	if !reflect.DeepEqual(genres["Danske film/dk-all"], []any{"Gyser", "Komedie"}) {
		t.Fatalf("dk-all genres=%v", genres["Danske film/dk-all"])
	}
	if !reflect.DeepEqual(genres["Danske serier/dks-all"], []any{"Drama", "Krimi", "Mysterier"}) {
		t.Fatalf("dks-all genres=%v", genres["Danske serier/dks-all"])
	}
	if !reflect.DeepEqual(genres["movie/dk-new"], []any{"Drama", "Komedie"}) {
		t.Fatalf("home row genres=%v", genres["movie/dk-new"])
	}
}

func TestShelfCatalogKeepsRealTypesAndFiltersByGenre(t *testing.T) {
	server := newDiscoverAddon(t)
	base := server.URL + "/" + testToken + "/catalog/"
	metas := func(path string) []string {
		t.Helper()
		response, body := get(t, base+path)
		if response.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, response.StatusCode, body)
		}
		var page struct {
			Metas []map[string]any `json:"metas"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, meta := range page.Metas {
			out = append(out, meta["id"].(string)+":"+meta["type"].(string))
		}
		return out
	}
	// Nuvio percent-encodes the shelf ("Danske film") in the path.
	if got := strings.Join(metas("Danske%20film/dk-all.json"), ","); got != "tt1:movie,tt3:movie,tt4:movie,tt5:movie" {
		t.Fatalf("shelf row=%s", got)
	}
	if got := strings.Join(metas("Danske%20film/dk-all/genre=Gyser.json"), ","); got != "tt3:movie,tt4:movie" {
		t.Fatalf("Gyser=%s", got)
	}
	// A Danish genre in the data and an English name from an old client.
	if got := strings.Join(metas("Danske%20film/dk-all/genre=Komedie&skip=1.json"), ","); got != "tt4:movie,tt5:movie" {
		t.Fatalf("Komedie skip=1: %s", got)
	}
	if got := strings.Join(metas("Danske%20film/dk-all/genre=Horror.json"), ","); got != "tt3:movie,tt4:movie" {
		t.Fatalf("Horror=%s", got)
	}
	if got := strings.Join(metas("Danske%20serier/dks-all/genre=Mysterier.json"), ","); got != "tt8:series,tt7:series" {
		t.Fatalf("series Mysterier=%s", got)
	}
	// Home rows and links saved before shelves still answer by media type.
	if got := strings.Join(metas("movie/dk-new.json"), ","); got != "tt1:movie,tt2:movie" {
		t.Fatalf("home row=%s", got)
	}
	if got := strings.Join(metas("movie/dk-all.json"), ","); got != "tt1:movie,tt3:movie,tt4:movie,tt5:movie" {
		t.Fatalf("legacy movie link=%s", got)
	}
	// Another library's shelf or the wrong media type is not this row.
	for _, path := range []string{"Danske%20serier/dk-all.json", "series/dk-all.json"} {
		if response, _ := get(t, base+path); response.StatusCode != 404 {
			t.Fatalf("%s: %d, want 404", path, response.StatusCode)
		}
	}
}

// smallRows lets the tests' few-title rows have a genre picker.
func smallRows(t *testing.T) {
	t.Helper()
	saved := genreMinRowTitles
	genreMinRowTitles = 1
	t.Cleanup(func() { genreMinRowTitles = saved })
}

func TestShortRowsGetNoGenrePicker(t *testing.T) {
	counter := &genreCounter{}
	for range genreMinRowTitles - 1 {
		counter.add([]string{"Action", "Drama"})
	}
	if got := counter.options(); got != nil {
		t.Fatalf("short row options=%v", got)
	}
	counter.add([]string{"Action"})
	if got := counter.options(); !reflect.DeepEqual(got, []string{"Action", "Drama"}) {
		t.Fatalf("full row options=%v", got)
	}
}

func TestGenreOptionsNeedTwoGenresWithTwoTitles(t *testing.T) {
	smallRows(t)
	counter := &genreCounter{}
	counter.add([]string{"Drama", "Sci-Fi & Fantasy"})
	counter.add([]string{"Drama", "Science Fiction"})
	if got := counter.options(); !reflect.DeepEqual(got, []string{"Drama", "Science fiction"}) {
		t.Fatalf("options=%v", got)
	}
	single := &genreCounter{}
	single.add([]string{"Drama"})
	single.add([]string{"Drama", "Western"})
	if got := single.options(); got != nil {
		t.Fatalf("one usable genre must give no picker, got %v", got)
	}
	if danishSortKey("Børn") < danishSortKey("Bz") || danishSortKey("Øst") < danishSortKey("Zoo") || danishSortKey("Æble") > danishSortKey("Ørn") {
		t.Fatal("æ, ø, å must sort after z, in that order")
	}
	// English, Danish and other spellings of a genre are the same genre.
	for _, picked := range []string{"Komedie", "Comedy", "komedie"} {
		if !hasGenre([]string{"Komedie"}, picked) || !hasGenre([]string{"Comedy"}, picked) {
			t.Fatalf("%q must match both spellings", picked)
		}
	}
	if !hasGenre([]string{"Sci-Fi & Fantasy"}, "Science fiction") || hasGenre([]string{"Drama"}, "Gyser") {
		t.Fatal("combined/unrelated genre match")
	}
	if got := itemGenreLabels([]string{"TV-Film", "TV Movie", "Sci-Fi"}); !reflect.DeepEqual(got, []string{"TV-film", "Science fiction"}) {
		t.Fatalf("aliases=%v", got)
	}
}
