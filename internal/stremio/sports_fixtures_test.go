package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixtureFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func fixtureWikitext(t *testing.T, name string) string {
	t.Helper()
	var body struct {
		Parse struct {
			Wikitext string `json:"wikitext"`
		} `json:"parse"`
	}
	if err := json.Unmarshal(fixtureFile(t, name), &body); err != nil {
		t.Fatal(err)
	}
	return body.Parse.Wikitext
}

type fixtureRoundTripper map[string][]byte

func (rt fixtureRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, ok := rt[req.URL.Path]
	if !ok {
		return nil, fmt.Errorf("no fixture for %s", req.URL.Path)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(raw)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Request:    req,
	}, nil
}

func fixtureClient(t *testing.T, routes map[string]string) *http.Client {
	t.Helper()
	rt := fixtureRoundTripper{}
	for path, name := range routes {
		rt[path] = fixtureFile(t, name)
	}
	return &http.Client{Transport: rt}
}

func wrestlingEventLines(events []wrestlingWikiEvent) []string {
	lines := make([]string, len(events))
	for i, event := range events {
		lines[i] = event.ID + "|" + event.Date + "|" + event.Name + "|" + event.Brand
	}
	return lines
}

func TestWrestlingParsingFixtures(t *testing.T) {
	cases := []struct {
		fixture string
		brand   string
		want    []string
	}{
		{
			"wrestling_wwe_wiki.json", "WWE", []string{
				"wwe:2026-05-23|2026-05-23|WWE Saturday Night's Main Event 2026|WWE",
				"wwe:2026-04-18|2026-04-18|WWE WrestleMania 42|WWE",
				"nxt:2026-03-07|2026-03-07|WWE NXT Vengeance Day 2026|NXT",
				"wwe:2026-01-31|2026-01-31|WWE Royal Rumble 2026|WWE",
				"wwe:2026-01-24|2026-01-24|WWE Saturday Night's Main Event 2026|WWE",
				"wwe:2025-02-01|2025-02-01|WWE Royal Rumble 2025|WWE",
			},
		},
		{
			"wrestling_aew_wiki.json", "AEW", []string{
				"aew:2026-06-28|2026-06-28|AEW Forbidden Door 2026|AEW",
				"aew:2026-03-15|2026-03-15|AEW Revolution 2026|AEW",
				"aew:2025-03-09|2025-03-09|AEW Revolution 2025|AEW",
			},
		},
	}
	for _, tc := range cases {
		events := parseWrestlingEvents(fixtureWikitext(t, tc.fixture), tc.brand)
		got := strings.Join(wrestlingEventLines(events), "\n")
		if got != strings.Join(tc.want, "\n") {
			t.Errorf("%s:\n%s\nwant:\n%s", tc.fixture, got, strings.Join(tc.want, "\n"))
		}
		if events != nil && events[0].Display == "" {
			t.Errorf("%s: missing display names", tc.fixture)
		}
	}

	// The TMDB JSON fixture: only this promotion's aired events with a poster
	// are listed, and duplicate titles fold to one key.
	var tmdb struct {
		Results []tmdbEventResult `json:"results"`
	}
	if err := json.Unmarshal(fixtureFile(t, "wrestling_tmdb_events.json"), &tmdb); err != nil {
		t.Fatal(err)
	}
	wwe := wrestlingPromotions[0]
	listed := []string{}
	for _, result := range tmdb.Results {
		if wrestlingEventListed(wwe, result, "2026-06-01") {
			listed = append(listed, fmt.Sprintf("%d:%s", result.ID, wrestlingEventKey(result.Title)))
		}
	}
	wantListed := "10:survivorserieswargames\n13:nxtstanddeliver\n14:nxtstanddeliver"
	if strings.Join(listed, "\n") != wantListed {
		t.Fatalf("listed=%v", listed)
	}
	if got := wrestlingEventKey("  WWE  NXT Stand & Deliver 2026 "); got != "nxtstanddeliver2026" {
		t.Fatalf("event key=%q", got)
	}

	// Malformed Wikipedia markup and truncated JSON must not panic.
	if events := parseWrestlingEvents(fixtureWikitext(t, "malformed_wikitext.json"), "WWE"); len(events) != 0 {
		t.Fatalf("malformed wikitext events=%v", events)
	}
	a := &addon{}
	a.wrestling.wikiURL = "https://wiki.test/w/api"
	a.ufc.client = fixtureClient(t, map[string]string{
		"/w/api": "malformed.json",
	})
	if _, err := a.wrestlingWikiEvents(context.Background(), wrestlingPromotion{Wiki: "List"}); err == nil {
		t.Fatal("truncated Wikipedia JSON accepted")
	}
	a.ufc.client = fixtureClient(t, map[string]string{
		"/w/api": "malformed_wikitext.json",
	})
	if _, err := a.wrestlingWikiEvents(context.Background(), wrestlingPromotion{Wiki: "List"}); err == nil {
		t.Fatal("empty malformed event list accepted")
	}
}

func TestUFCParsingFixtures(t *testing.T) {
	want := []ufcEvent{
		{"2027-01-09", "UFC 335: Oliveira vs. Lopes"},
		{"2026-11-28", "UFC Fight Night: Adesanya vs. Magomedov"},
		{"2026-11-21", "UFC Fight Night: Procházka vs. Stirling"},
		{"2026-11-14", "UFC 334: Gane vs. Hokit"},
		{"2026-06-14", "UFC Freedom 250"},
		{"2025-12-13", "UFC on ESPN: Royval vs. Kape"},
	}
	events := parseUFCEvents(fixtureWikitext(t, "ufc_events.json"))
	if len(events) != len(want) {
		t.Fatalf("events=%v", events)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Errorf("event %d = %+v, want %+v", i, events[i], want[i])
		}
	}
	if !events[1].fightNight() || !events[2].fightNight() || !events[5].fightNight() || events[0].fightNight() || events[3].fightNight() || events[4].fightNight() {
		t.Fatal("tab classification")
	}
	if events[0].year() != 2027 || events[0].id() != "ufc:2027-01-09" {
		t.Fatalf("event id/year=%+v", events[0])
	}
	if day, err := parseWikiDate("2026", "Nov", "21"); err != nil || day != "2026-11-21" {
		t.Fatalf("numeric month date=%q err=%v", day, err)
	}
	if day, err := parseWikiDate("2026", "November", "21"); err != nil || day != "2026-11-21" {
		t.Fatalf("full month date=%q err=%v", day, err)
	}
	if _, err := parseWikiDate("2026", "Feb", "30"); err == nil {
		t.Fatal("impossible date accepted")
	}

	// The saved Wikipedia JSON is parsed through the production JSON client.
	a := &addon{}
	a.ufc.eventsURL = "https://wiki.test/ufc.json"
	a.ufc.client = fixtureClient(t, map[string]string{"/ufc.json": "ufc_events.json"})
	loaded, err := a.ufcEvents(context.Background())
	if err != nil || len(loaded) != len(want) {
		t.Fatalf("loaded=%v err=%v", loaded, err)
	}
	// Truncated JSON and malformed markup return errors, not panics.
	bad := &addon{}
	bad.ufc.eventsURL = "https://wiki.test/ufc.json"
	bad.ufc.client = fixtureClient(t, map[string]string{"/ufc.json": "malformed.json"})
	if _, err := bad.ufcEvents(context.Background()); err == nil {
		t.Fatal("truncated UFC JSON accepted")
	}
	empty := &addon{}
	empty.ufc.eventsURL = "https://wiki.test/ufc.json"
	empty.ufc.client = fixtureClient(t, map[string]string{"/ufc.json": "malformed_wikitext.json"})
	if _, err := empty.ufcEvents(context.Background()); err == nil {
		t.Fatal("malformed UFC wikitext accepted")
	}

	// TheSportsDB JSON fixture: card number, fighters and venue are matched
	// to Wikipedia's card name.
	c := &ufcCache{
		gate:       &sportsDBGate{interval: time.Microsecond},
		artworkURL: "https://sportsdb.test/artwork.json",
		client:     fixtureClient(t, map[string]string{"/artwork.json": "ufc_artwork.json"}),
	}
	event := ufcEvent{Date: "2026-11-21", Name: "UFC Fight Night: Procházka vs. Stirling"}
	art, found, err := c.lookupArtworkOn(context.Background(), event, "2026-11-21")
	if err != nil || !found {
		t.Fatalf("artwork found=%v err=%v", found, err)
	}
	if art.Event != "UFC Fight Night 294 Procházka vs Stirling" || art.Poster != "https://img/p294.jpg" ||
		art.Background != "https://img/f294.jpg" || art.Description != "Light heavyweight main event." ||
		art.Venue != "Arena, Al Rayyan, Qatar" {
		t.Fatalf("artwork=%+v", art)
	}
	if got := ufcDisplayName(event, art); got != "UFC Fight Night 294: Procházka vs. Stirling" {
		t.Fatalf("display name=%q", got)
	}
	if got := ufcDisplayName(ufcEvent{Date: "2026-11-14", Name: "UFC 334: Gane vs. Hokit"}, art); got != "UFC 334: Gane vs. Hokit" {
		t.Fatalf("numbered card display name=%q", got)
	}
	if got := ufcNameOverlap("UFC Fight Night: Procházka vs. Stirling", art.Event); got != 2 {
		t.Fatalf("name overlap=%d", got)
	}
	if got := ufcNameOverlap("UFC 334: Gane vs. Hokit", "UFC 334 Gane vs Hokit"); got != 3 {
		t.Fatalf("numbered card overlap=%d", got)
	}
	c.client = fixtureClient(t, map[string]string{"/artwork.json": "malformed.json"})
	if _, _, err := c.lookupArtworkOn(context.Background(), event, "2026-11-21"); err == nil {
		t.Fatal("truncated artwork JSON accepted")
	}

	// Malformed wikitext must not panic.
	if events := parseUFCEvents(fixtureWikitext(t, "malformed_wikitext.json")); len(events) != 0 {
		t.Fatalf("malformed wikitext events=%v", events)
	}
	for _, raw := range []string{"", "==Past events==", "==Past events==\n|-\n|{{dts|2026|Nov|21}}", "==Scheduled events==\n{|"} {
		if events := parseUFCEvents(raw); len(events) != 0 {
			t.Errorf("parseUFCEvents(%q)=%v", raw, events)
		}
	}
}

func TestBoxingParsingFixtures(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	day := fixtureFile(t, "boxing_day.json")
	empty := fixtureFile(t, "boxing_empty.json")
	get := func(_ context.Context, address string, out any) error {
		parsed, err := url.Parse(address)
		if err != nil {
			return err
		}
		raw := empty
		if parsed.Query().Get("d") == "2026-11-28" {
			raw = day
		}
		return json.Unmarshal(raw, out)
	}
	a := &addon{}
	a.boxing.url = "https://sportsdb.test/eventsday"
	a.boxing.gate = &sportsDBGate{interval: time.Microsecond}
	a.boxing.get = get
	a.boxing.now = func() time.Time { return now }

	var fights []boxingFight
	deadline := time.Now().Add(5 * time.Second)
	for {
		var complete bool
		fights, complete = a.boxingFights()
		if complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("boxing fixture days never fetched")
		}
		time.Sleep(time.Millisecond)
	}
	got := make([]string, len(fights))
	for i, fight := range fights {
		got[i] = fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s", fight.ID, fight.Date, fight.Name,
			fight.Poster, fight.Background, fight.Description, fight.Venue)
	}
	want := []string{
		"3006|2026-11-28|Bad Local vs Date|https://img/badlocal.jpg|||",
		"3001|2026-11-28|Agit Kabayel vs Nelson Hysa|https://img/kab.jpg|https://img/kab_fan.jpg||Arena, Cologne, Germany",
		"3002|2026-11-27|Canelo Álvarez vs. Christian Mbilli|https://img/canelo_t.jpg|https://img/canelo_t.jpg|Super fight.|T-Mobile Arena, Las Vegas, USA",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("fights:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if fight, ok := a.boxingFightByID("boxing:3001"); !ok || fight.Name != "Agit Kabayel vs Nelson Hysa" {
		t.Fatalf("fight by id=%+v ok=%v", fight, ok)
	}
	if _, ok := a.boxingFightByID("boxing:abc"); ok {
		t.Fatal("non-numeric boxing id accepted")
	}

	// Malformed saved state and malformed page JSON must not panic.
	c := boxingCache{path: filepath.Join("testdata", "malformed.json")}
	c.loadLocked()
	if c.days == nil || len(c.days) != 0 {
		t.Fatalf("malformed saved days=%v", c.days)
	}
	var body struct {
		Events []sportsDBEvent `json:"events"`
	}
	if err := json.Unmarshal(fixtureFile(t, "malformed.json"), &body); err == nil {
		t.Fatal("truncated boxing JSON accepted")
	}
}
