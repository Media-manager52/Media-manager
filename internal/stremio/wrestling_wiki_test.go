package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const wweWikitext = `Intro
==Past events==
{|id="Past_events_2026" class="sortable wikitable"
|-
! scope="col"| Date
! scope="col"| Event
|-
|January 24
|[[Saturday Night's Main Event XLIII|Saturday Night's Main Event]]
|[[Bell Centre]]
|12,891
|-
|January 31
|[[Royal Rumble (2026)|Royal Rumble]]<ref>{{cite web|title=x}}</ref>
|Riyadh
|-style="background: #FFFF80
|March 7
|[[NXT Vengeance Day (2026)|Vengeance Day]]
|-style="background: #B9E2C9
|March 8
|[[Triplemanía XXXIV]]
|-
|April 18
| rowspan="2" |[[WrestleMania 42]]
|50,816
|-
|April 19
|55,256
|[[CM Punk]] (c) vs. [[Roman Reigns]]
|-
|May 23
|[[Saturday Night's Main Event XLIV|Saturday Night's Main Event]]
|}
==Upcoming events==
{|id="Upcoming"
|-
|December 31
|[[Future Show]]
|}`

const aewWikitext = `==Past events==
===2025===
{| class="sortable wikitable"
! scope="col" | Event
! scope="col" | Date
|-
! scope="row"|[[Revolution (2025)|Revolution]]<ref>x</ref>
|March 9
|[[Los Angeles, California]]
|}
===2026===
{| class="sortable wikitable"
|-
! scope="row"|[[Revolution (2026)|Revolution]]
|March 15
|Somewhere
|}
==Former==`

// The WWE and AEW rows list Wikipedia's events, which include the ones
// TMDB names without the promotion (WrestleMania 42, Royal Rumble), with
// TMDB's artwork where TMDB has the event; the stream search sends
// Media Manager the brand's name and the event's day.
func TestWrestlingRowsFromWikipedia(t *testing.T) {
	wiki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := wweWikitext
		if strings.Contains(r.URL.Query().Get("page"), "Elite") {
			text = aewWikitext
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"parse": map[string]any{"wikitext": text}})
	}))
	defer wiki.Close()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/discover/movie" && r.URL.Query().Get("with_companies") == "146598" && r.URL.Query().Get("page") == "1":
			_, _ = w.Write([]byte(`{"results":[
				{"id":1,"title":"WrestleMania 42","poster_path":"/wm.jpg","backdrop_path":"/wmb.jpg","release_date":"2026-04-19","overview":"Las Vegas"},
				{"id":2,"title":"WrestleMania 42 Kickoff","poster_path":"/k.jpg","backdrop_path":"/kb.jpg","release_date":"2026-04-18"},
				{"id":3,"title":"WWE Saturday Night's Main Event","poster_path":"/snme.jpg","release_date":"2026-05-23"}]}`))
		case r.URL.Path == "/search/movie" && r.URL.Query().Get("query") == "Royal Rumble":
			_, _ = w.Write([]byte(`{"results":[{"id":4,"title":"Royal Rumble 2026","poster_path":"/rr.jpg","release_date":"2026-01-31"},{"id":5,"title":"Royal Rumble 2025","poster_path":"/old.jpg","release_date":"2025-02-01"}]}`))
		default:
			_, _ = w.Write([]byte(`{"results":[]}`))
		}
	}))
	defer tmdb.Close()
	var mu sync.Mutex
	var sent []map[string]any
	mm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"data":{"releases":[],"providers":[{"name":"X","state":"complete"}]}}`))
	}))
	defer mm.Close()
	cfg := config{AddonToken: testToken, WrestlingWikiURL: wiki.URL, UsenetEnabled: true, UsenetStateDir: t.TempDir(), MMBaseURL: mm.URL, MMOwnerToken: "owner"}
	a := newAddon(cfg, newMediaManager(mm.URL, "owner", mm.Client()), cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")

	get := func(path string) (int, string) {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+path, nil))
		return w.Code, w.Body.String()
	}
	code, body := get("/catalog/movie/wrestling-wwe-events.json")
	var row struct {
		Metas []map[string]any `json:"metas"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &row) != nil {
		t.Fatalf("%d %s", code, body)
	}
	names := []string{}
	for _, meta := range row.Metas {
		names = append(names, meta["id"].(string)+" "+meta["name"].(string))
	}
	want := []string{
		"wwe:2026-05-23 WWE Saturday Night's Main Event 2026",
		"wwe:2026-04-18 WWE WrestleMania 42",
		"nxt:2026-03-07 WWE NXT Vengeance Day 2026",
		"wwe:2026-01-31 WWE Royal Rumble 2026",
		"wwe:2026-01-24 WWE Saturday Night's Main Event 2026",
	}
	if strings.Join(names, "\n") != strings.Join(want, "\n") {
		t.Fatalf("row:\n%s", strings.Join(names, "\n"))
	}
	if row.Metas[1]["poster"] != "https://image.tmdb.org/t/p/w500/wm.jpg" || row.Metas[1]["background"] != tmdbImageBase+"/wmb.jpg" ||
		row.Metas[3]["poster"] != "https://image.tmdb.org/t/p/w500/rr.jpg" || row.Metas[0]["poster"] != "https://image.tmdb.org/t/p/w500/snme.jpg" {
		t.Fatalf("artwork: %v", row.Metas)
	}
	// TMDB lacks Vengeance Day and the January show: they borrow the
	// newest poster of their brand.
	if row.Metas[2]["poster"] != "https://image.tmdb.org/t/p/w500/snme.jpg" || row.Metas[4]["poster"] != "https://image.tmdb.org/t/p/w500/snme.jpg" {
		t.Fatalf("fallback posters: %v", row.Metas)
	}

	code, body = get("/catalog/movie/wrestling-aew-events.json")
	if code != 200 || !strings.Contains(body, `"aew:2026-03-15"`) || !strings.Contains(body, `"aew:2025-03-09"`) || !strings.Contains(body, "AEW Revolution 2025") {
		t.Fatalf("aew: %d %s", code, body)
	}

	// A restart lists the row again before answering the title page.
	restarted := newAddon(cfg, nil, cinemeta{})
	restarted.tmdb = a.tmdb
	w := httptest.NewRecorder()
	restarted.routes().ServeHTTP(w, httptest.NewRequest("GET", "/"+testToken+"/meta/movie/wwe:2026-04-18.json", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"WWE WrestleMania 42"`) || !strings.Contains(w.Body.String(), "Las Vegas") {
		t.Fatalf("meta: %d %s", w.Code, w.Body)
	}

	target, ok := parseStreamTarget("movie", "wwe:2026-01-31")
	if !ok {
		t.Fatal("wrestling id rejected")
	}
	if _, err := a.usenet.search(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0]["event_id"] != "wwe:2026-01-31" || sent[0]["title"] != "WWE Royal Rumble 2026" || sent[0]["year"] != float64(2026) || sent[0]["imdb_id"] != nil {
		t.Fatalf("payload=%v", sent)
	}
	if got := wrestlingSearchEventID("wwe:2026-01-31-2"); got != "wwe:2026-01-31" {
		t.Fatalf("event id %q", got)
	}
}
