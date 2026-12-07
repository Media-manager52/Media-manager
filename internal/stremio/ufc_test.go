package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const ufcTestWikitext = `Intro
==Scheduled events==
{| id="Scheduled events" class="sortable wikitable"
! scope="col" | Event
! scope="col" | Date
|-
|[[UFC 335|UFC 335: Oliveira vs. Lopes]]
|{{dts|2099|Dec|12}}
|[[T-Mobile Arena]]
|-
|[[UFC Fight Night: Adesanya vs. Magomedov]]
|{{dts|2026|Nov|28}}
|[[Climate Pledge Arena]]
|}

==Past events==
{{sticky header}}
{| id="Past events" class="sticky-header sortable wikitable"
! scope="col" | #
! scope="col" | Event
|-
|799
|[[UFC Fight Night: Procházka vs. Stirling]]
|{{dts|2026|Nov|21}}
|[[Ali Bin Hamad al-Attiyah Arena]]
|<ref>{{Cite web|title=UFC Fight Night 294 post-event facts}}</ref>
|-
|798
|[[UFC 334|UFC 334: Gane vs. Hokit]]
|{{dts|2026|Nov|14}}
|[[Madison Square Garden]]
|-
|777
|[[UFC Freedom 250]]
|{{dts|2026|Jun|14}}
|-
|758
|[[UFC on ESPN: Royval vs. Kape]]
|{{dts|2025|Dec|13}}
|}
`

func TestParseUFCEvents(t *testing.T) {
	events := parseUFCEvents(ufcTestWikitext)
	want := []ufcEvent{
		{"2099-12-12", "UFC 335: Oliveira vs. Lopes"},
		{"2026-11-28", "UFC Fight Night: Adesanya vs. Magomedov"},
		{"2026-11-21", "UFC Fight Night: Procházka vs. Stirling"},
		{"2026-11-14", "UFC 334: Gane vs. Hokit"},
		{"2026-06-14", "UFC Freedom 250"},
		{"2025-12-13", "UFC on ESPN: Royval vs. Kape"},
	}
	if len(events) != len(want) {
		t.Fatalf("events=%v", events)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Errorf("event %d = %+v, want %+v", i, events[i], want[i])
		}
	}
	if !events[1].fightNight() || !events[5].fightNight() || events[3].fightNight() || events[4].fightNight() {
		t.Fatal("tab classification")
	}
}

// The UFC tile lists aired cards from the event list in two tabs, with
// TheSportsDB artwork and the Fight Night number; streams are searched in
// Media Manager by event id with Wikipedia's name.
func TestUFCRowsMetaAndStreamSearch(t *testing.T) {
	var wikiCalls atomic.Int32
	wiki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wikiCalls.Add(1)
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "MediaManagerStremioAddon/") {
			http.Error(w, "no agent", http.StatusForbidden)
			return
		}
		raw, _ := json.Marshal(map[string]any{"parse": map[string]any{"wikitext": ufcTestWikitext}})
		_, _ = w.Write(raw)
	}))
	defer wiki.Close()
	sportsdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("l") != "4443" {
			http.Error(w, "league", http.StatusBadRequest)
			return
		}
		switch r.URL.Query().Get("d") {
		case "2026-11-21":
			_, _ = w.Write([]byte(`{"events":[{"strEvent":"UFC Fight Night 294 Procházka vs Stirling","idLeague":"4443","strDescriptionEN":"Light heavyweight main event.","strVenue":"Arena","strCity":"Al Rayyan","strCountry":"Qatar","strPoster":"https://img/p294.jpg","strFanart":"https://img/f294.jpg","strResult":"Stirling def. Procházka"}]}`))
		case "2026-11-14":
			_, _ = w.Write([]byte(`{"events":[{"strEvent":"UFC 334 Gane vs Hokit","idLeague":"4443","strThumb":"https://img/t334.jpg"}]}`))
		case "2025-12-14": // filed under the UTC date
			_, _ = w.Write([]byte(`{"events":[{"strEvent":"UFC Fight Night 266 Royval vs Kape","idLeague":"4443","strPoster":"https://img/p266.jpg"}]}`))
		case "2026-11-29": // the day after Adesanya vs. Magomedov holds another card
			_, _ = w.Write([]byte(`{"events":[{"strEvent":"UFC Fight Night 999 Someone vs Other","idLeague":"4443","strPoster":"https://img/wrong.jpg"}]}`))
		default:
			_, _ = w.Write([]byte(`{"events":null}`))
		}
	}))
	defer sportsdb.Close()
	var sent []map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body)
		_, _ = w.Write([]byte(`{"data":{"releases":[]}}`))
	}))
	defer mm.Close()

	cfg := config{UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner", AddonToken: testToken, UFCEventsURL: wiki.URL, UFCArtworkURL: sportsdb.URL}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.sportsDB.interval = time.Millisecond

	// The first build queues the artwork; wait for the background fetcher.
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	a.ufcRow(t.Context(), true, now)
	a.ufcRow(t.Context(), false, now)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, complete := a.ufcRow(t.Context(), true, now); complete {
			if _, complete := a.ufcRow(t.Context(), false, now); complete {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("artwork never arrived")
		}
		time.Sleep(5 * time.Millisecond)
	}
	nights, _ := a.ufcRow(t.Context(), true, now)
	if len(nights) != 3 || nights[0]["id"] != "ufc:2026-11-28" || nights[1]["name"] != "UFC Fight Night 294: Procházka vs. Stirling" ||
		nights[1]["poster"] != "https://img/p294.jpg" || nights[1]["background"] != "https://img/f294.jpg" || nights[2]["name"] != "UFC on ESPN: Royval vs. Kape" || nights[2]["poster"] != "https://img/p266.jpg" ||
		nights[0]["poster"] != ufcFallbackPoster {
		t.Fatalf("fight nights=%v", nights)
	}
	if description, _ := nights[1]["description"].(string); !strings.Contains(description, "Al Rayyan") || strings.Contains(description, "def.") {
		t.Fatalf("description=%q", description)
	}
	big, _ := a.ufcRow(t.Context(), false, now)
	if len(big) != 2 || big[0]["id"] != "ufc:2026-11-14" || big[0]["poster"] != "https://img/t334.jpg" || big[1]["name"] != "UFC Freedom 250" {
		t.Fatalf("big events=%v (the future UFC 335 must not be listed)", big)
	}
	if calls := wikiCalls.Load(); calls != 1 {
		t.Fatalf("event list fetched %d times", calls)
	}

	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/movie/ufc:2026-11-21.json", nil))
	var page struct {
		Meta map[string]any `json:"meta"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Meta["name"] != "UFC Fight Night 294: Procházka vs. Stirling" || page.Meta["released"] != "2026-11-21T00:00:00.000Z" {
		t.Fatalf("meta: %d %s", w.Code, w.Body)
	}

	target, ok := parseStreamTarget("movie", "ufc:2026-11-21")
	if !ok {
		t.Fatal("ufc id rejected")
	}
	if _, ok := parseStreamTarget("series", "ufc:2026-11-21"); ok {
		t.Fatal("ufc id accepted as a series")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0]["event_id"] != "ufc:2026-11-21" || sent[0]["title"] != "UFC Fight Night: Procházka vs. Stirling" || sent[0]["year"] != float64(2026) ||
		sent[0]["imdb_id"] != nil || sent[0]["kind"] != "movie" {
		t.Fatalf("payload=%v", sent)
	}

	folder, ok := a.ufcFolder(t.Context())
	// UFC 334 has a thumb but no fanart of its own: the thumb is its background.
	if !ok || folder.Title != "UFC" || len(folder.Sources) != 2 || folder.CoverImageURL != "https://img/t334.jpg" || folder.CoverEmoji != "" {
		t.Fatalf("folder=%+v", folder)
	}
	if folder.Sources[0].Type != ufcShelf {
		t.Fatalf("UFC tab type=%q", folder.Sources[0].Type)
	}
	shelf := httptest.NewRecorder()
	a.routes().ServeHTTP(shelf, httptest.NewRequest("GET", "/"+testToken+"/catalog/UFC/ufc-fight-nights.json", nil))
	if shelf.Code != 200 || !strings.Contains(shelf.Body.String(), `"type":"movie"`) {
		t.Fatalf("UFC shelf: %d %s", shelf.Code, shelf.Body)
	}
	manifest := httptest.NewRecorder()
	a.routes().ServeHTTP(manifest, httptest.NewRequest("GET", "/"+testToken+"/manifest.json", nil))
	if !strings.Contains(manifest.Body.String(), `"ufc-fight-nights"`) || !strings.Contains(manifest.Body.String(), `"ufc:"`) {
		t.Fatalf("manifest=%s", manifest.Body)
	}

	// The artwork is saved: a restart serves it without asking TheSportsDB.
	cfg.UFCArtworkURL = "http://127.0.0.1:1/unreachable"
	restarted := newAddon(cfg, nil, cinemeta{})
	if art, known := restarted.ufc.artworkFor(ufcEvent{Date: "2026-11-21"}); !known || art.Poster != "https://img/p294.jpg" {
		t.Fatalf("saved artwork=%+v known=%v", art, known)
	}

	kids := newAddon(config{AddonToken: testToken, KidsMode: true, UFCEventsURL: wiki.URL}, nil, cinemeta{})
	if kids.ufcEnabled() || len(kids.ufcManifestRows()) != 0 {
		t.Fatal("UFC offered in kids mode")
	}
}
