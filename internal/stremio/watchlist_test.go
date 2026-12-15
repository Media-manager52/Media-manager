package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

type memoryWatchlist struct{ items map[string][]WatchItem }

func (m *memoryWatchlist) Add(_ context.Context, viewerID string, item WatchItem) error {
	kept := make([]WatchItem, 0, len(m.items[viewerID]))
	for _, existing := range m.items[viewerID] {
		if existing.IMDb != item.IMDb {
			kept = append(kept, existing)
		}
	}
	m.items[viewerID] = append([]WatchItem{item}, kept...)
	return nil
}

func (m *memoryWatchlist) Remove(_ context.Context, viewerID, imdb string) error {
	kept := make([]WatchItem, 0, len(m.items[viewerID]))
	for _, item := range m.items[viewerID] {
		if item.IMDb != imdb {
			kept = append(kept, item)
		}
	}
	m.items[viewerID] = kept
	return nil
}

func (m *memoryWatchlist) List(_ context.Context, viewerID string) ([]WatchItem, error) {
	return append([]WatchItem(nil), m.items[viewerID]...), nil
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
	if len(films) == 0 || films[0].ID != "tt0388595" || films[0].Places[0] != "Min liste #1" || films[0].Phase != phasePersonal {
		t.Fatalf("films = %+v", films)
	}
	for _, film := range films {
		if film.ID == "tt9999999" {
			t.Fatal("a saved title outside the catalogs was prepared")
		}
	}
}

func TestMinListeIsNewestFirstAndOnlyThePersonsOwnList(t *testing.T) {
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	a := &addon{watchlist: list}
	one, two := "0190a1b2-0000-7000-8000-000000000001", "0190a1b2-0000-7000-8000-000000000002"
	for _, item := range []WatchItem{
		{IMDb: "tt0000001", Kind: "movie", Title: "Oldest"},
		{IMDb: "tt0000002", Kind: "movie", Title: "Middle"},
		{IMDb: "tt0000003", Kind: "movie", Title: "Newest"},
	} {
		if err := list.Add(context.Background(), one, item); err != nil {
			t.Fatal(err)
		}
	}
	if err := list.Add(context.Background(), two, WatchItem{IMDb: "tt0000009", Kind: "movie", Title: "Other"}); err != nil {
		t.Fatal(err)
	}
	// Adding an existing title keeps one entry.
	if err := list.Add(context.Background(), one, WatchItem{IMDb: "tt0000001", Kind: "movie", Title: "Oldest"}); err != nil {
		t.Fatal(err)
	}
	if len(list.items[one]) != 3 {
		t.Fatalf("duplicate add changed the list: %+v", list.items[one])
	}
	catalog := func(viewerID, kind string) []map[string]any {
		request := httptest.NewRequest(http.MethodGet, "/x/catalog/"+kind+"/mm-min-liste.json", nil)
		request = request.WithContext(withViewer(request.Context(), requestViewer{ID: viewerID, Profile: "main"}))
		request.SetPathValue("type", kind)
		request.SetPathValue("rest", "mm-min-liste.json")
		recorder := httptest.NewRecorder()
		a.catalog(recorder, request)
		var body struct {
			Metas []map[string]any `json:"metas"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatalf("catalog body %q: %v", recorder.Body.String(), err)
		}
		return body.Metas
	}
	metas := catalog(one, "movie")
	ids := []string{}
	for _, meta := range metas {
		ids = append(ids, meta["id"].(string))
	}
	if got := strings.Join(ids, ","); got != "tt0000001,tt0000003,tt0000002" {
		t.Fatalf("newest first = %s", got)
	}
	if metas[0]["name"] != "Oldest" || metas[0]["type"] != "movie" {
		t.Fatalf("meta = %v", metas[0])
	}
	if other := catalog(two, "movie"); len(other) != 1 || other[0]["id"] != "tt0000009" {
		t.Fatalf("other person's row = %v", other)
	}
	if series := catalog(one, "series"); len(series) != 0 {
		t.Fatalf("movie list leaked into series row: %v", series)
	}
}

func TestPersonalManifestMinListeRowShowsOnlyThatViewersList(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	unge, err := viewers.add("Unge", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	if err := list.Add(context.Background(), liv.ID, WatchItem{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026}); err != nil {
		t.Fatal(err)
	}
	if err := list.Add(context.Background(), unge.ID, WatchItem{IMDb: "tt0388595", Kind: "series", Title: "Extreme Makeover: Home Edition", Year: 2003}); err != nil {
		t.Fatal(err)
	}
	kids := newTeenKidsAddon(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, nil, kids)

	_, manifest := get(t, server.URL+"/"+liv.Token+"/manifest.json")
	if !strings.Contains(manifest, `"id":"mm-min-liste"`) || !strings.Contains(manifest, `"name":"Min liste"`) {
		t.Fatalf("personal manifest has no Min liste row: %s", manifest)
	}
	_, body := get(t, server.URL+"/"+liv.Token+"/catalog/movie/mm-min-liste.json")
	if !strings.Contains(body, `"id":"tt0000001"`) || strings.Contains(body, "tt0388595") {
		t.Fatalf("Liv movie row = %s", body)
	}
	if _, body = get(t, server.URL+"/"+liv.Token+"/catalog/series/mm-min-liste.json"); strings.Contains(body, "tt0388595") || strings.Contains(body, "tt0000001") {
		t.Fatalf("Liv series row = %s", body)
	}
	if _, body = get(t, server.URL+"/"+unge.Token+"/catalog/series/mm-min-liste.json"); !strings.Contains(body, `"id":"tt0388595"`) || strings.Contains(body, "tt0000001") {
		t.Fatalf("Unge series row = %s", body)
	}
	if _, body = get(t, server.URL+"/"+unge.Token+"/catalog/movie/mm-min-liste.json"); strings.Contains(body, "tt0000001") {
		t.Fatalf("Unge movie row = %s", body)
	}
}

func TestKidsMinListeNeverShowsAdultOrTeenTitles(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	unge, err := viewers.add("Unge", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	for _, item := range []WatchItem{
		{IMDb: "tt0133093", Kind: "movie", Title: "The Matrix", Year: 1999},
		{IMDb: "tt0388595", Kind: "series", Title: "Extreme Makeover: Home Edition", Year: 2003},
		{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026},
	} {
		if err := list.Add(context.Background(), liv.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	if err := list.Add(context.Background(), unge.ID, WatchItem{IMDb: "tt0388595", Kind: "series", Title: "Extreme Makeover: Home Edition", Year: 2003}); err != nil {
		t.Fatal(err)
	}
	kids := newTeenKidsAddon(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, nil, kids)

	response, portal := get(t, server.URL+"/"+liv.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK || !strings.Contains(portal, "Rasmus Klump") {
		t.Fatalf("Børn Min side: %d", response.StatusCode)
	}
	for _, hidden := range []string{"The Matrix", "Extreme Makeover"} {
		if strings.Contains(portal, hidden) {
			t.Fatalf("Børn Min side showed %q", hidden)
		}
	}
	_, body := get(t, server.URL+"/"+liv.Token+"/catalog/movie/mm-min-liste.json")
	if !strings.Contains(body, `"id":"tt0000001"`) || strings.Contains(body, "tt0133093") {
		t.Fatalf("Børn movie row = %s", body)
	}
	if _, body = get(t, server.URL+"/"+liv.Token+"/catalog/series/mm-min-liste.json"); strings.Contains(body, "tt0388595") {
		t.Fatalf("Børn series row = %s", body)
	}
	_, body = get(t, server.URL+"/"+unge.Token+"/catalog/series/mm-min-liste.json")
	if !strings.Contains(body, `"id":"tt0388595"`) {
		t.Fatalf("Unge series row = %s", body)
	}
	_, body = get(t, server.URL+"/"+unge.Token+"/catalog/movie/mm-min-liste.json")
	if strings.Contains(body, "tt0133093") {
		t.Fatalf("Unge got an adult title outside the kids catalogs: %s", body)
	}
}

func TestRenamedViewerKeepsMinListeInManifestAndCatalog(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	list := &memoryWatchlist{items: map[string][]WatchItem{}}
	if err := list.Add(context.Background(), liv.ID, WatchItem{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026}); err != nil {
		t.Fatal(err)
	}
	kids := newTeenKidsAddon(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, nil, kids)

	renamed, err := viewers.update("Liv", ptr("Mor"), nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.ID != liv.ID || renamed.Token != liv.Token || renamed.Name != "Mor" {
		t.Fatalf("renamed = %+v, was %+v", renamed, liv)
	}
	_, manifest := get(t, server.URL+"/"+liv.Token+"/manifest.json")
	if !strings.Contains(manifest, `"id":"mm-min-liste"`) {
		t.Fatalf("manifest after rename = %s", manifest)
	}
	_, body := get(t, server.URL+"/"+liv.Token+"/catalog/movie/mm-min-liste.json")
	if !strings.Contains(body, `"id":"tt0000001"`) || !strings.Contains(body, `"name":"Rasmus Klump"`) {
		t.Fatalf("catalog after rename = %s", body)
	}
}

func TestMinListeHandlerKeepsOrderFiltersAgeAndInvalidatesETag(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	adult, err := viewers.add("Voksen", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := viewers.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	list := &memoryWatchlist{items: map[string][]WatchItem{
		adult.ID: {
			{IMDb: "tt0000003", Kind: "movie", Title: "Third", Year: 2003},
			{IMDb: "tt0000001", Kind: "movie", Title: "First", Year: 2001},
			{IMDb: "tt0000002", Kind: "movie", Title: "Second", Year: 2002},
		},
		child.ID: {
			{IMDb: "tt0388595", Kind: "series", Title: "Extreme Makeover: Home Edition", Year: 2003},
			{IMDb: "tt0133093", Kind: "movie", Title: "The Matrix", Year: 1999},
			{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026},
		},
	}}
	kids := newTeenKidsAddon(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, nil, kids)

	// The person's Min side order is preserved, and an empty poster gets the
	// same metahub fallback as the other catalog rows.
	catalogURL := server.URL + "/" + adult.Token + "/catalog/movie/" + watchlistCatalogID + ".json"
	response, body := get(t, catalogURL)
	etag := response.Header.Get("ETag")
	if response.StatusCode != http.StatusOK || etag == "" {
		t.Fatalf("catalog: status %d etag %q body %s", response.StatusCode, etag, body)
	}
	var payload struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, meta := range payload.Metas {
		ids = append(ids, meta["id"].(string))
	}
	if got := strings.Join(ids, ","); got != "tt0000003,tt0000001,tt0000002" {
		t.Fatalf("order = %s", got)
	}
	if got := payload.Metas[0]["poster"]; got != "https://images.metahub.space/poster/medium/tt0000003/img" {
		t.Fatalf("fallback poster = %v", got)
	}

	// A watchlist write changes the row and its ETag; the old ETag is no
	// longer answered with 304.
	if err := list.Add(context.Background(), adult.ID, WatchItem{IMDb: "tt0000004", Kind: "movie", Title: "Newest", Year: 2024}); err != nil {
		t.Fatal(err)
	}
	response, body = get(t, catalogURL, "If-None-Match", etag)
	if response.StatusCode != http.StatusOK || response.Header.Get("ETag") == "" || response.Header.Get("ETag") == etag {
		t.Fatalf("after write: status %d etag %q old %q", response.StatusCode, response.Header.Get("ETag"), etag)
	}
	if !strings.HasPrefix(body, `{"metas":[{"id":"tt0000004"`) {
		t.Fatalf("new item not first: %s", body)
	}

	// Børn never sees teen-only or adult titles; its remaining movie shows.
	_, body = get(t, server.URL+"/"+child.Token+"/catalog/movie/"+watchlistCatalogID+".json")
	if !strings.Contains(body, `"id":"tt0000001"`) || strings.Contains(body, "tt0388595") || strings.Contains(body, "tt0133093") {
		t.Fatalf("Børn movie row = %s", body)
	}
	_, body = get(t, server.URL+"/"+child.Token+"/catalog/series/"+watchlistCatalogID+".json")
	if strings.Contains(body, "tt0388595") || strings.Contains(body, "tt0133093") || strings.Contains(body, "tt0000001") {
		t.Fatalf("Børn series row = %s", body)
	}
	_, body = get(t, server.URL+"/"+adult.Token+"/catalog/series/"+watchlistCatalogID+".json")
	if strings.Contains(body, "tt0388595") || strings.Contains(body, "tt0133093") {
		t.Fatalf("adult series row = %s", body)
	}
}
