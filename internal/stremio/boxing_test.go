package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The Boxing tile lists TheSportsDB's boxing fights of the last months,
// fetched day by day and saved; a fight's streams are searched in Media
// Manager by its fighters and local date.
// waitForBoxingSaves lets the background writer finish before the test's
// folder is removed.
func waitForBoxingSaves(t *testing.T, c *boxingCache) {
	t.Cleanup(func() {
		waitFor(t, func() bool {
			c.mu.Lock()
			version := c.daysVersion
			c.mu.Unlock()
			c.dayWriter.mu.Lock()
			defer c.dayWriter.mu.Unlock()
			return c.dayWriter.written >= version
		})
	})
}

func TestBoxingRowMetaAndStreamSearch(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	sportsdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("l") != "4445" {
			_, _ = w.Write([]byte(`{"events":null}`))
			return
		}
		switch r.URL.Query().Get("d") {
		case "2026-11-28":
			_, _ = w.Write([]byte(`{"events":[{"idEvent":"3001","strEvent":"Agit Kabayel vs Nelson Hysa","idLeague":"4445","dateEvent":"2026-11-28","dateEventLocal":"2026-11-28","strPoster":"https://img/kab.jpg","strFanart":"https://img/kabf.jpg","strVenue":"Arena","strCity":"Cologne"}]}`))
		case "2026-11-01":
			_, _ = w.Write([]byte(`{"events":[
				{"idEvent":"3002","strEvent":"Canelo Álvarez vs Christian Mbilli","idLeague":"4445","dateEvent":"2026-11-01","dateEventLocal":"2026-10-31","strPoster":"https://img/canelo.jpg"},
				{"idEvent":"3003","strEvent":"Boxing Awards Night","idLeague":"4445","dateEvent":"2026-11-01"},
				{"idEvent":"3004","strEvent":"Someone vs Other","idLeague":"4445","dateEvent":"2026-11-01","strPostponed":"yes"}]}`))
		default:
			_, _ = w.Write([]byte(`{"events":null}`))
		}
	}))
	defer sportsdb.Close()
	var mu sync.Mutex
	var sent []map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		if body["event_id"] == "boxing:2026-10-31" {
			_, _ = w.Write([]byte(`{"data":{"releases":[{"id":"r1","title":"Boxing.2026.10.31.Saul.Canelo.Alvarez.vs.Christian.Mbilli.1080p.HDTV.H.264-NGP","indexer":"X"}],"providers":[{"name":"X","state":"complete"}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"releases":[],"providers":[{"name":"X","state":"complete"},{"name":"Y","state":"unavailable"}]}}`))
	}))
	defer mm.Close()
	state := t.TempDir()
	cfg := config{UsenetEnabled: true, UsenetStateDir: state, MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken, UFCArtworkURL: sportsdb.URL}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.sportsDB.interval = time.Millisecond
	a.boxing.now = func() time.Time { return now }
	a.boxing.checkInterval = time.Millisecond
	waitForBoxingSaves(t, &a.boxing)

	deadline := time.Now().Add(5 * time.Second)
	var metas []map[string]any
	for {
		var complete bool
		if metas, complete = a.boxingRow(); complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("boxing days never fetched")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != boxingDays {
		t.Fatalf("%d requests for %d days", calls.Load(), boxingDays)
	}
	// Kabayel vs. Hysa has no uploads and is left out.
	if len(metas) != 1 || metas[0]["name"] != "Canelo Álvarez vs Christian Mbilli" ||
		metas[0]["released"] != "2026-10-31T00:00:00.000Z" || metas[0]["poster"] != "https://img/canelo.jpg" {
		t.Fatalf("metas=%v", metas)
	}
	mu.Lock()
	sent = nil
	mu.Unlock()

	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/movie/boxing:3001.json", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Agit Kabayel vs Nelson Hysa"`) || !strings.Contains(w.Body.String(), "Cologne") {
		t.Fatalf("meta: %d %s", w.Code, w.Body)
	}
	target, ok := parseStreamTarget("movie", "boxing:3002")
	if !ok {
		t.Fatal("boxing id rejected")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0]["event_id"] != "boxing:2026-10-31" || sent[0]["title"] != "Canelo Álvarez vs Christian Mbilli" || sent[0]["year"] != float64(2026) || sent[0]["imdb_id"] != nil {
		t.Fatalf("payload=%v", sent)
	}
	folder, ok := a.boxingFolder()
	if !ok || folder.Title != "Boksning" || folder.CoverImageURL != "" || folder.CoverEmoji != "🥊" || folder.Sources[0].Type != boxingShelf {
		t.Fatalf("folder=%+v", folder)
	}
	shelf := httptest.NewRecorder()
	a.routes().ServeHTTP(shelf, httptest.NewRequest("GET", "/"+testToken+"/catalog/Boksning/boxing-fights.json", nil))
	if shelf.Code != 200 || !strings.Contains(shelf.Body.String(), `"metas"`) {
		t.Fatalf("Boksning shelf: %d %s", shelf.Code, shelf.Body)
	}

	// Saved: a restart asks only for the recent days again.
	restarted := newAddon(cfg, nil, cinemeta{})
	restarted.boxing.now = func() time.Time { return now.Add(13 * time.Hour) }
	restarted.sportsDB.interval = time.Millisecond
	waitForBoxingSaves(t, &restarted.boxing)
	before := calls.Load()
	if fight, ok := restarted.boxingFightByID("boxing:3002"); !ok || fight.Date != "2026-10-31" {
		t.Fatalf("saved fight=%+v ok=%v", fight, ok)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		if _, complete := restarted.boxingRow(); complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("recent days never refreshed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := calls.Load() - before; got != boxingRecentDays {
		// Past midnight: the new day and the two before it, nothing older.
		t.Fatalf("%d requests after restart", got)
	}

	kids := newAddon(config{AddonToken: testToken, KidsMode: true, UFCArtworkURL: sportsdb.URL}, nil, cinemeta{})
	if kids.boxingEnabled() {
		t.Fatal("boxing offered in kids mode")
	}
}
