package stremio

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortalShowsOnlyThePersonsOwnPage(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(48 * time.Hour)
	if _, err := viewers.update("Liv", nil, nil, nil, nil, nil, &end); err != nil {
		t.Fatal(err)
	}
	if _, err := viewers.add("Unge", "teen", nil); err != nil {
		t.Fatal(err)
	}
	server := newTeenKidsServerWith(t, viewers)
	page := server.URL + "/" + liv.Token + "/" + portalSegment

	response, body := get(t, page)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, want := range []string{"Hej Liv", "Børn", "Du har et gæstepas", "/" + liv.Token + "/manifest.json", "<svg", "/collections.json"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	for _, leak := range []string{testToken, "Unge</", "Hej Unge"} {
		if strings.Contains(body, leak) {
			t.Fatalf("page leaks %q", leak)
		}
	}
	if csp := response.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") || strings.Contains(csp, "script-src") {
		t.Fatalf("csp = %q", csp)
	}

	// The profile's shared token has no personal page.
	if response, _ := get(t, server.URL+"/"+testToken+"/"+portalSegment); response.StatusCode == http.StatusOK {
		t.Fatal("shared token served a personal page")
	}

	// Saving from the page itself works.
	form := url.Values{"device": {"hd"}, "dolby_vision": {"no"}}
	request, _ := http.NewRequest(http.MethodPost, page, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", server.URL)
	response, err = http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("save status %d", response.StatusCode)
	}
	if saved, _ := viewers.lookup(liv.Token); saved.Device != "hd" || saved.DolbyVision != "no" || saved.Profile != "kids" {
		t.Fatalf("saved viewer = %+v", saved)
	}

	// Another site cannot change it, and invalid values are refused.
	for _, origin := range []string{"https://evil.example", ""} {
		form := url.Values{"device": {"4k"}, "dolby_vision": {"yes"}}
		request, _ := http.NewRequest(http.MethodPost, page, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("origin %q status %d", origin, response.StatusCode)
		}
	}
	if saved, _ := viewers.lookup(liv.Token); saved.Device != "hd" {
		t.Fatalf("cross-site post changed the viewer: %+v", saved)
	}
}

func TestPortalWatchesListsOwnRecentTitlesOnce(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{ViewerID: "liv", Viewer: "Liv", Title: "Frost", Year: 2013, IMDb: "tt1", SizeBytes: 100, PositionBytes: 95, LastActivity: now.Add(-time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Frost", Year: 2013, IMDb: "tt1", SizeBytes: 100, PositionBytes: 10, LastActivity: now.Add(-3 * time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Bluey", Season: 2, Episode: 3, IMDb: "tt2", SizeBytes: 100, PositionBytes: 40, LastActivity: now.Add(-26 * time.Hour)},
		{ViewerID: "other", Viewer: "Liv", Title: "Hemmelig", IMDb: "tt3", LastActivity: now.Add(-time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Gammel", IMDb: "tt4", LastActivity: now.AddDate(0, 0, -40)},
	}
	watches := portalWatches(tracker, Viewer{ID: "liv", Name: "Liv"}, now)
	if len(watches) != 2 {
		t.Fatalf("watches = %+v", watches)
	}
	if watches[0].Title != "Frost" || !watches[0].Done || watches[0].When != "i dag" || watches[0].Detail != "(2013)" {
		t.Fatalf("first = %+v", watches[0])
	}
	if watches[1].Title != "Bluey" || watches[1].Done || watches[1].When != "i går" || watches[1].Detail != "sæson 2, afsnit 3" {
		t.Fatalf("second = %+v", watches[1])
	}
}
