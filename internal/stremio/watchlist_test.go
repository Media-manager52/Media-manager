package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

type memoryWatchlist struct{ items map[string][]WatchItem }

func (m *memoryWatchlist) Add(_ context.Context, viewerID string, item WatchItem) error {
	for _, existing := range m.items[viewerID] {
		if existing.IMDb == item.IMDb {
			return nil
		}
	}
	m.items[viewerID] = append([]WatchItem{item}, m.items[viewerID]...)
	return nil
}

func (m *memoryWatchlist) Remove(_ context.Context, viewerID, imdb string) error {
	kept := m.items[viewerID][:0]
	for _, item := range m.items[viewerID] {
		if item.IMDb != imdb {
			kept = append(kept, item)
		}
	}
	m.items[viewerID] = kept
	return nil
}

func (m *memoryWatchlist) List(_ context.Context, viewerID string) ([]WatchItem, error) {
	return m.items[viewerID], nil
}

func (m *memoryWatchlist) ProfileTitles(context.Context, string, int) ([]WatchItem, error) {
	var all []WatchItem
	for _, items := range m.items {
		all = append(all, items...)
	}
	return all, nil
}

func TestMinListeSearchesOwnCatalogAndBecomesAPersonalRow(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, _ := viewers.add("Liv", "kids", nil)
	teen, _ := viewers.add("Unge", "teen", nil)
	liv.ID, teen.ID = "0190a1b2-0000-7000-8000-00000000000a", "0190a1b2-0000-7000-8000-00000000000b" // PostgreSQL gives every person an id
	a := newTeenKidsAddon(t)
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	a.watchlist = list
	page := func(viewer Viewer, method string, form url.Values) string {
		target := "https://kids.example.test/" + viewer.Token + "/min-side"
		var request *http.Request
		if method == http.MethodGet {
			request = httptest.NewRequest(method, target+"?"+form.Encode(), nil)
		} else {
			request = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			request.Header.Set("Origin", "https://kids.example.test")
		}
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, nil, viewer, a, viewer.Token)
		return recorder.Body.String()
	}
	// Børn does not find the teen-only title; Unge does.
	if body := page(liv, http.MethodGet, url.Values{"q": {"extreme"}}); !strings.Contains(body, "Ingen titler fundet") {
		t.Fatal("Børn found a teen-only title")
	}
	if body := page(teen, http.MethodGet, url.Values{"q": {"extreme"}}); !strings.Contains(body, "Extreme Makeover") {
		t.Fatal("Unge did not find the teen title")
	}
	if body := page(liv, http.MethodGet, url.Values{"q": {"rasmus"}}); !strings.Contains(body, "Tilføj Rasmus Klump til Min liste") {
		t.Fatal("search result lacks the add button")
	}
	body := page(liv, http.MethodPost, url.Values{"action": {"watch_add"}, "imdb": {"tt0000001"}})
	if !strings.Contains(body, "Rasmus Klump er gemt på Min liste") || len(list.items[liv.ID]) != 1 {
		t.Fatalf("not saved: %v", list.items)
	}
	// A teen-only or unknown title cannot be added by a Børn person.
	for _, imdb := range []string{"tt0388595", "tt9999999"} {
		if body := page(liv, http.MethodPost, url.Values{"action": {"watch_add"}, "imdb": {imdb}}); !strings.Contains(body, "kan ikke gemmes her") {
			t.Fatalf("%s accepted", imdb)
		}
	}
	// The list is a personal row in that person's own address.
	request := httptest.NewRequest(http.MethodGet, "/x/catalog/movie/mm-min-liste.json", nil)
	request = request.WithContext(withViewer(request.Context(), requestViewer{ID: liv.ID, Name: "Liv", Profile: "kids"}))
	request.SetPathValue("type", "movie")
	request.SetPathValue("rest", "mm-min-liste.json")
	recorder := httptest.NewRecorder()
	a.catalog(recorder, request)
	if !strings.Contains(recorder.Body.String(), `"name":"Rasmus Klump"`) {
		t.Fatalf("row = %s", recorder.Body.String())
	}
	if rows := a.watchlistManifestRows(request.Context()); len(rows) != 2 {
		t.Fatalf("manifest rows = %v", rows)
	}
	if rows := a.watchlistManifestRows(context.Background()); len(rows) != 0 {
		t.Fatal("shared link got a personal row")
	}
	if body := page(liv, http.MethodPost, url.Values{"action": {"watch_remove"}, "imdb": {"tt0000001"}}); !strings.Contains(body, "Fjernet fra Min liste") || len(list.items[liv.ID]) != 0 {
		t.Fatal("not removed")
	}
}

func TestPremeasureRunsSavedTitlesFirst(t *testing.T) {
	a := newTeenKidsAddon(t)
	a.watchlist = &memoryWatchlist{items: map[string][]WatchItem{"x": {{IMDb: "tt0388595", Kind: "series"}, {IMDb: "tt9999999", Kind: "movie"}}}}
	films := a.premeasureFilms()
	if len(films) == 0 || films[0].ID != "tt0388595" || films[0].Places[0] != "Min liste #1" || films[0].Phase != phaseFirstScreen {
		t.Fatalf("films = %+v", films)
	}
	for _, film := range films {
		if film.ID == "tt9999999" {
			t.Fatal("a saved title outside the catalogs was prepared")
		}
	}
}
