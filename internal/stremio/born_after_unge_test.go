package stremio

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Somebody moved from Unge to Børn keeps the address, the app and the history.
// None of them may bring back what only teenagers may see.
func TestMovedFromUngeToBornNothingOfUngeIsLeft(t *testing.T) {
	kids := newTeenKidsAddon(t)
	kids.usenet = &usenetService{a: kids, reports: map[target]sourceReport{}}
	for id, title := range map[string]string{"tt0388595": "Ungdomsserien", "tt0000001": "Rasmus Klump"} {
		kind := "movie"
		if id == "tt0388595" {
			kind = "series"
		}
		searched := target{Kind: kind, IMDb: id}
		kids.usenet.reports[searched] = sourceReport{Target: searched, Title: title, At: time.Now()}
	}
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{RecordID: "teen", ViewerID: liv.ID, Viewer: "Liv", Kind: "series", IMDb: "tt0388595", Title: "Ungdomsserien", SizeBytes: 100, PositionBytes: 40, DurationSeconds: 1200, LastActivity: time.Now()},
		{RecordID: "both", ViewerID: liv.ID, Viewer: "Liv", Kind: "movie", IMDb: "tt0000001", Title: "Rasmus Klump", SizeBytes: 100, PositionBytes: 40, DurationSeconds: 1200, LastActivity: time.Now()},
	}
	handler, err := newProfileHandler(viewers, tracker, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	own := server.URL + "/" + liv.Token
	pages := []string{"/" + portalSegment, "/sources"}
	for _, page := range pages {
		if _, body := get(t, own+page); !strings.Contains(body, "Ungdomsserien") || !strings.Contains(body, "Rasmus Klump") {
			t.Fatalf("%s for Unge lacks a title", page)
		}
	}
	response, _ := get(t, own+"/manifest.json")
	teenTag := response.Header.Get("ETag")
	if teenTag == "" {
		t.Fatal("no ETag for Unge")
	}
	time.Sleep(10 * time.Millisecond)
	if _, err := viewers.update("Liv", nil, nil, nil, nil, ptr("kids"), nil); err != nil {
		t.Fatal(err)
	}
	viewers.checkedAt = time.Time{}
	for _, page := range pages {
		if _, body := get(t, own+page); strings.Contains(body, "Ungdomsserien") || !strings.Contains(body, "Rasmus Klump") {
			t.Errorf("%s still names the teen title for Børn, or lost the other", page)
		}
	}
	// Ten minutes watched are ten minutes watched, whatever the title was.
	if _, body := get(t, own+"/"+portalSegment); !strings.Contains(body, "16 min") {
		t.Error("the week lost the time of the hidden title")
	}
	// A new catalog without the title no longer says that it was for teenagers.
	snapshot := *kids.currentSnapshot()
	snapshot.byID = maps.Clone(snapshot.byID)
	snapshot.Catalogs = maps.Clone(snapshot.Catalogs)
	delete(snapshot.byID, "tt0388595")
	snapshot.Catalogs["unge-serier-popular"] = nil
	kids.snapshot.Store(&snapshot)
	if _, body := get(t, own+"/"+portalSegment); strings.Contains(body, "Ungdomsserien") || !strings.Contains(body, "Rasmus Klump") {
		t.Error("the teen title came back when it left the catalog")
	}
	// The app asks whether the list it kept is still right.
	response, body := get(t, own+"/manifest.json", "If-None-Match", teenTag)
	if response.StatusCode != http.StatusOK || strings.Contains(manifestCatalogIDs(t, body), "unge-") {
		t.Fatalf("the list for Unge is still right for Børn: %d", response.StatusCode)
	}
	ownTag := response.Header.Get("ETag")
	if ownTag == "" || ownTag == teenTag {
		t.Fatalf("ETag for Børn %q, for Unge %q", ownTag, teenTag)
	}
	if response, err := http.Head(own + "/manifest.json"); err != nil || response.Header.Get("ETag") != ownTag {
		t.Fatalf("HEAD: %v, ETag differs from GET", err)
	}
	if response, body := get(t, own+"/manifest.json", "If-None-Match", ownTag); response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("unchanged list: %d %q", response.StatusCode, body)
	}
}

// Nuvio sometimes asks with a TMDB id. When TMDB does not answer the first
// time, the title must not come out the second.
func TestTeenTitleAskedByTMDBIDStaysHiddenWhenTMDBStumbles(t *testing.T) {
	for _, resource := range []string{"stream", "meta"} {
		var calls atomic.Int32
		tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"Extreme Makeover: Home Edition","first_air_date":"2003-12-03","external_ids":{"imdb_id":"tt0388595"}}`))
		}))
		kids := newTeenKidsAddon(t)
		kids.tmdb = newTMDBResolver(tmdb.URL, "token")
		viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
		child, _ := viewers.add("Liv", "kids", nil)
		handler, err := newProfileHandler(viewers, nil, kids)
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(handler)
		path := "/stream/series/tmdb:101:5:13.json"
		if resource == "meta" {
			path = "/meta/series/tmdb:101.json"
		}
		_, body := get(t, server.URL+"/"+child.Token+path)
		if strings.Contains(body, "/play/") || strings.Contains(body, "Extreme Makeover") {
			t.Errorf("%s: Børn got the teen title: %s", resource, body)
		}
		if calls.Load() < 2 {
			t.Errorf("%s: TMDB was asked %d times; the test no longer tests anything", resource, calls.Load())
		}
		server.Close()
		tmdb.Close()
	}
}

// A row may have the id the library's search would get. The library must then
// still be known, for it says that the row is for teenagers.
func TestTeenRowNamedLikeTheSearchStaysHiddenForBorn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalogs-kids.json")
	if err := os.WriteFile(path, []byte(`{"libraries":[
		{"id":"unge-film","name":"Film for unge","type":"movie","teen":true,"rows":[{"id":"unge-film-search","name":"Search"},{"id":"unge-film-popular","name":"Populære"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := loadCatalogSet(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.libraries) != 1 || !set.libraries[0].Teen {
		t.Fatalf("libraries = %+v", set.libraries)
	}
	if set.byID["unge-film-search"].Search {
		t.Fatal("the row lost its id to the search")
	}
}

func TestOldHistoryRowsAreGone(t *testing.T) {
	kids := newTeenKidsAddon(t)
	kids.usenet = &usenetService{a: kids}
	handler, err := newProfileHandler(nil, nil, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	for _, row := range []string{"movie/history-movies", "series/history-series"} {
		if response, _ := get(t, server.URL+"/"+testToken+"/catalog/"+row+".json"); response.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", row, response.StatusCode)
		}
	}
}
