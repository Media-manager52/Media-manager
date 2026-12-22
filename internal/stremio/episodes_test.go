package stremio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEpisodeRowsListNewAndUpcomingEpisodes(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[
		{"id":"dks","name":"Danske serier","type":"series","rows":[{"id":"dks-new","name":"Nye serier"},
			{"id":"dks-new-episodes","name":"Nye afsnit","episodes":"new","days":30},
			{"id":"dks-upcoming","name":"Kommende afsnit","episodes":"upcoming","days":365}]},
		{"id":"dkm","name":"Danske film","type":"movie","rows":[{"id":"dkm-new","name":"Nye film"}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{
		"dks-new":[{"id":"tt1","type":"series","name":"Borgen","poster":"https://img/borgen.jpg"},
		           {"id":"tt2","type":"series","name":"Matador"},{"id":"tt3","type":"series","name":"Ukendt"},
		           {"id":"tt4","type":"series","name":"Go' morgen Danmark","genres":["Talk","News"]}],
		"dkm-new":[{"id":"tt9","type":"movie","name":"Druk"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Sunday 30 Nov 2026, 10:00 in Copenhagen.
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/find/tt1":
			_, _ = io.WriteString(w, `{"tv_results":[{"id":11}]}`)
		case "/find/tt2":
			_, _ = io.WriteString(w, `{"tv_results":[{"id":22}]}`)
		case "/find/tt3":
			_, _ = io.WriteString(w, `{"tv_results":[]}`)
		case "/tv/11":
			if r.URL.Query().Get("language") != "da-DK" {
				t.Errorf("language=%q", r.URL.Query().Get("language"))
			}
			_, _ = io.WriteString(w, `{"status":"Returning Series","backdrop_path":"/borgen.jpg",
				"last_episode_to_air":{"season_number":4,"episode_number":4,"name":"Afsnit 4","air_date":"2026-11-29","overview":"Birgitte rejser."},
				"next_episode_to_air":{"season_number":4,"episode_number":5,"name":"Finalen","air_date":"2026-12-01"}}`)
		case "/tv/22":
			_, _ = io.WriteString(w, `{"status":"Ended","last_episode_to_air":{"season_number":1,"episode_number":24,"name":"Slut","air_date":"2026-06-01"},"next_episode_to_air":null}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdb.Close()
	cfg := config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath, UsenetStateDir: dir}
	a := newAddon(cfg, nil, cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	a.episodes.now = func() time.Time { return now }
	a.episodes.pace = 0
	checked, failed, err := a.refreshEpisodes(context.Background())
	if err != nil || checked != 3 || failed != 0 {
		t.Fatalf("refresh: checked=%d failed=%d err=%v", checked, failed, err)
	}
	server := httptest.NewServer(a.routes())
	defer server.Close()

	type metas struct {
		Metas []map[string]any `json:"metas"`
	}
	row := func(id string) []map[string]any {
		t.Helper()
		response, body := get(t, server.URL+"/"+testToken+"/catalog/series/"+id+".json")
		var out metas
		if response.StatusCode != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatalf("%s: %d %s", id, response.StatusCode, body)
		}
		return out.Metas
	}
	// Matador ended in June; tmdb has no "Ukendt".
	for _, id := range []string{newEpisodesRowID, "dks-new-episodes"} {
		got := row(id)
		if len(got) != 1 || got[0]["id"] != "tt1" || got[0]["releaseInfo"] != "I går · S4 E4" ||
			got[0]["poster"] != "https://img/borgen.jpg" || got[0]["background"] != tmdbImageBase+"/borgen.jpg" {
			t.Fatalf("%s: %+v", id, got)
		}
		// A generic title ("Afsnit 4") is left out.
		if d, _ := got[0]["description"].(string); !strings.HasPrefix(d, "Nyt afsnit: S4 E4 · I går\n\nBirgitte rejser.") {
			t.Fatalf("description %q", d)
		}
	}
	// The library's own row also answers under its shelf (Discover Type).
	if response, body := get(t, server.URL+"/"+testToken+"/catalog/Danske%20serier/dks-new-episodes.json"); response.StatusCode != 200 || !strings.Contains(body, `"tt1"`) {
		t.Fatalf("shelf episode row: %d %s", response.StatusCode, body)
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/catalog/Danske%20film/dks-new-episodes.json"); response.StatusCode != 404 {
		t.Fatalf("other shelf: %d", response.StatusCode)
	}
	for _, id := range []string{upcomingEpisodesRowID, "dks-upcoming"} {
		got := row(id)
		if len(got) != 1 || got[0]["releaseInfo"] != "I morgen · S4 E5" {
			t.Fatalf("%s: %+v", id, got)
		}
		if d, _ := got[0]["description"].(string); !strings.HasPrefix(d, "Næste afsnit: S4 E5 «Finalen» · I morgen") {
			t.Fatalf("description %q", d)
		}
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/catalog/movie/"+newEpisodesRowID+".json"); response.StatusCode != 404 {
		t.Fatalf("movie episode row: %d", response.StatusCode)
	}

	// Two days later the announced episode has aired: it moves to "Nye
	// afsnit" without another TMDB check.
	now = now.Add(48 * time.Hour)
	if got := row(newEpisodesRowID); len(got) != 1 || got[0]["releaseInfo"] != "I går · S4 E5" {
		t.Fatalf("after airing: %+v", got)
	}
	if got := row(upcomingEpisodesRowID); len(got) != 0 {
		t.Fatalf("aired episode still upcoming: %+v", got)
	}

	// The manifest has the home rows and the library rows; the collection
	// tile has the library rows as tabs.
	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	for _, want := range []string{`"id":"new-episodes"`, `"id":"upcoming-episodes"`, `"id":"dks-new-episodes"`, `"id":"dks-upcoming"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("manifest lacks %s: %s", want, body)
		}
	}
	_, body = get(t, server.URL+"/"+testToken+"/collections.json")
	if !strings.Contains(body, `"catalogId":"dks-new-episodes"`) || !strings.Contains(body, `"catalogId":"dks-upcoming"`) {
		t.Fatalf("collection lacks episode tabs: %s", body)
	}

	// Nothing is due an hour later, and a restart reads the saved file.
	now = time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	before := calls.Load()
	if checked, _, _ := a.refreshEpisodes(context.Background()); checked != 0 || calls.Load() != before {
		t.Fatalf("refreshed again: %d shows, %d calls", checked, calls.Load()-before)
	}
	again := newEpisodeSchedule(dir)
	if show, ok := again.get("tt1"); !ok || show.TMDBID != 11 || show.Next == nil || show.Next.Name != "Finalen" {
		t.Fatalf("saved schedule: %+v %v", show, ok)
	}
	// A day later Borgen (still running) is due again, Matador (ended) not.
	now = now.Add(24 * time.Hour)
	if !a.episodes.due(mustShow(t, a, "tt1"), true) || a.episodes.due(mustShow(t, a, "tt2"), true) {
		t.Fatal("running shows are checked every few hours, ended ones weekly")
	}
}

func mustShow(t *testing.T, a *addon, id string) showSchedule {
	t.Helper()
	show, ok := a.episodes.get(id)
	if !ok {
		t.Fatalf("no schedule for %s", id)
	}
	return show
}

func TestEpisodeRefreshStopsWhenTMDBIsDown(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs.json")
	snapshotPath := filepath.Join(dir, "snapshot.json")
	_ = os.WriteFile(configPath, []byte(`{"libraries":[{"id":"s","name":"Serier","type":"series","rows":[{"id":"s-all","name":"Alle"},{"id":"s-new","name":"Nye afsnit","episodes":"new"}]}]}`), 0o600)
	items := []string{}
	for _, id := range []string{"tt1", "tt2", "tt3", "tt4", "tt5", "tt6", "tt7"} {
		items = append(items, `{"id":"`+id+`","type":"series","name":"`+id+`"}`)
	}
	_ = os.WriteFile(snapshotPath, []byte(`{"catalogs":{"s-all":[`+strings.Join(items, ",")+`]}}`), 0o600)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer tmdb.Close()
	a := newAddon(config{AddonToken: testToken, CatalogConfig: configPath, CatalogSnapshot: snapshotPath}, nil, cinemeta{})
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	a.episodes.pace = 0
	checked, failed, err := a.refreshEpisodes(context.Background())
	if err == nil || checked != episodeMaxFailures || failed != episodeMaxFailures {
		t.Fatalf("checked=%d failed=%d err=%v", checked, failed, err)
	}
	// A failed show is retried after an hour, not after a day.
	show := mustShow(t, a, "tt1")
	if show.Error == "" || a.episodes.due(show, true) {
		t.Fatalf("failed show: %+v", show)
	}
	show.CheckedAt = show.CheckedAt.Add(-episodeFailedRetry)
	if !a.episodes.due(show, true) {
		t.Fatal("failed show not retried after an hour")
	}
}

func TestAirLabel(t *testing.T) {
	today := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for air, want := range map[string]string{
		"2026-11-30": "I dag",
		"2026-12-01": "I morgen",
		"2026-11-29": "I går",
		"2026-12-06": "Søn. 6. dec.",
		"2027-01-04": "Man. 4. jan. 2027",
		"":           "",
	} {
		if got := airLabel(air, today); got != want {
			t.Errorf("airLabel(%q)=%q want %q", air, got, want)
		}
	}
}

func TestKidsProfileKeepsKidsSeriesInEpisodeRows(t *testing.T) {
	kidsShow := catalogSnapshotItem{ID: "tt1", Genres: []string{"Animation", "Kids"}}
	talk := catalogSnapshotItem{ID: "tt2", Genres: []string{"Talk"}}
	if !dailyShow(kidsShow, false) || dailyShow(kidsShow, true) || !dailyShow(talk, true) {
		t.Fatal("kids series belong in the kids profile's episode rows only; talk shows in neither")
	}
	cartoon := catalogSnapshotItem{ID: "tt3", Genres: []string{"Animation", "Comedy", "Family"}}
	if !dailyShow(cartoon, false) || dailyShow(cartoon, true) {
		t.Fatal("children's cartoons belong in the kids profile's episode rows only")
	}
	if dailyShow(catalogSnapshotItem{Genres: []string{"Animation", "Comedy"}}, false) {
		t.Fatal("adult animation (The Simpsons) stays")
	}
	if !dailyShow(catalogSnapshotItem{Genres: []string{"Reality"}, Language: "en"}, false) {
		t.Fatal("foreign reality leaves the main profile's episode rows")
	}
	for _, show := range []catalogSnapshotItem{{Genres: []string{"Reality"}, Language: "da"}, {Genres: []string{"Reality"}}} {
		if dailyShow(show, false) {
			t.Fatalf("Danish (or unknown-language) reality stays: %+v", show)
		}
	}
}

func TestEpisodesExcludeKeepsAShowOutOfEpisodeRows(t *testing.T) {
	a := &addon{}
	a.catalogSet.Store(&catalogSet{episodesExclude: map[string]bool{"tt0414777": true}})
	if !a.skipEpisodes(catalogSnapshotItem{ID: "tt0414777", Genres: []string{"Comedy"}}) || a.skipEpisodes(catalogSnapshotItem{ID: "tt1", Genres: []string{"Comedy"}}) {
		t.Fatal("episodes_exclude")
	}
}

func TestDanishEpisodeIsNewOnItsAirDate(t *testing.T) {
	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	show := showSchedule{Next: &airedEpisode{Season: 1, Episode: 1, AirDate: "2026-12-01"}}
	if got := show.latest(today, true); got == nil || got.Episode != 1 {
		t.Fatal("a julekalender's first episode is new on 1 December")
	}
	if show.upcoming(today, true) != nil {
		t.Fatal("today's Danish episode is out, not upcoming")
	}
	if show.latest(today, false) != nil || show.upcoming(today, false) == nil {
		t.Fatal("an American episode dated today is out in Denmark tomorrow")
	}
	danish := catalogSnapshotItem{Language: "da"}
	if !airsSameDay(danish) || airsSameDay(catalogSnapshotItem{Language: "en"}) || airsSameDay(catalogSnapshotItem{}) {
		t.Fatal("airsSameDay")
	}
}

func TestRunningShowsAreAskedAgainWithinHours(t *testing.T) {
	now := time.Date(2026, 12, 2, 16, 0, 0, 0, time.UTC)
	s := &episodeSchedule{now: func() time.Time { return now }}
	running := showSchedule{Status: "Returning Series", CheckedAt: now.Add(-4 * time.Hour)}
	if !s.due(running, true) {
		t.Fatal("a running show checked 4 hours ago is due (TMDB adds the next episode on the day)")
	}
	running.CheckedAt = now.Add(-time.Hour / 2)
	if s.due(running, true) {
		t.Fatal("a show checked half an hour ago is not due")
	}
	aired := showSchedule{Status: "Returning Series", Next: &airedEpisode{AirDate: "2026-12-02"}, CheckedAt: now.Add(-90 * time.Minute)}
	if !s.due(aired, true) {
		t.Fatal("a show whose next episode has aired is asked again after an hour")
	}
	ended := showSchedule{Status: "Ended", CheckedAt: now.Add(-48 * time.Hour)}
	if s.due(ended, true) {
		t.Fatal("ended shows stay weekly")
	}
}

func TestEpisodeRefreshLogOmitsZeroFailures(t *testing.T) {
	okLine := episodeRefreshLog(5, 0)
	if okLine != "episodes: checked 5 shows on TMDB" {
		t.Fatalf("okLine=%q", okLine)
	}
	warnLine := episodeRefreshLog(5, 2)
	if warnLine != "episodes: checked 5 shows on TMDB (2 failed)" {
		t.Fatalf("warnLine=%q", warnLine)
	}
}

func fetchScheduleForTest(t *testing.T, body string) showSchedule {
	t.Helper()
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer tmdb.Close()
	a := &addon{}
	a.tmdb = newTMDBResolver(tmdb.URL, "token")
	show, err := a.fetchShowSchedule(context.Background(), "tt1", 11)
	if err != nil {
		t.Fatal(err)
	}
	return show
}

func checkAiredEpisode(t *testing.T, got, want *airedEpisode) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatalf("got %+v, want nil", got)
		}
		return
	}
	if got == nil || got.Season != want.Season || got.Episode != want.Episode || got.AirDate != want.AirDate {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestNextEpisodeGoesToNextSeason(t *testing.T) {
	show := fetchScheduleForTest(t, `{"status":"Returning Series",
		"last_episode_to_air":{"season_number":1,"episode_number":10,"name":"Finale","air_date":"2026-11-24"},
		"next_episode_to_air":{"season_number":2,"episode_number":1,"name":"Premiere","air_date":"2026-12-08"}}`)
	checkAiredEpisode(t, show.Last, &airedEpisode{Season: 1, Episode: 10, AirDate: "2026-11-24"})
	checkAiredEpisode(t, show.Next, &airedEpisode{Season: 2, Episode: 1, AirDate: "2026-12-08"})

	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	checkAiredEpisode(t, show.latest(today, false), &airedEpisode{Season: 1, Episode: 10, AirDate: "2026-11-24"})
	checkAiredEpisode(t, show.upcoming(today, false), &airedEpisode{Season: 2, Episode: 1, AirDate: "2026-12-08"})

	after := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	checkAiredEpisode(t, show.latest(after, false), &airedEpisode{Season: 2, Episode: 1, AirDate: "2026-12-08"})
	checkAiredEpisode(t, show.upcoming(after, false), nil)
}

func TestEpisodeExtractionSkipsSpecials(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantLast *airedEpisode
		wantNext *airedEpisode
	}{
		{
			name: "special as next episode",
			body: `{"status":"Returning Series",
				"last_episode_to_air":{"season_number":2,"episode_number":5,"air_date":"2026-11-24"},
				"next_episode_to_air":{"season_number":0,"episode_number":1,"air_date":"2026-12-01"}}`,
			wantLast: &airedEpisode{Season: 2, Episode: 5, AirDate: "2026-11-24"},
			wantNext: nil,
		},
		{
			name: "special as last episode",
			body: `{"status":"Returning Series",
				"last_episode_to_air":{"season_number":0,"episode_number":1,"air_date":"2026-11-24"},
				"next_episode_to_air":{"season_number":2,"episode_number":6,"air_date":"2026-12-01"}}`,
			wantLast: nil,
			wantNext: &airedEpisode{Season: 2, Episode: 6, AirDate: "2026-12-01"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			show := fetchScheduleForTest(t, tc.body)
			checkAiredEpisode(t, show.Last, tc.wantLast)
			checkAiredEpisode(t, show.Next, tc.wantNext)
		})
	}
}

func TestNextEpisodeMissingNumbers(t *testing.T) {
	cases := []struct{ name, body string }{
		{"no episode number", `{"status":"Returning Series",
			"next_episode_to_air":{"season_number":2,"air_date":"2026-12-08"}}`},
		{"episode zero", `{"status":"Returning Series",
			"next_episode_to_air":{"season_number":2,"episode_number":0,"air_date":"2026-12-08"}}`},
		{"no season number", `{"status":"Returning Series",
			"next_episode_to_air":{"episode_number":1,"air_date":"2026-12-08"}}`},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			show := fetchScheduleForTest(t, tc.body)
			checkAiredEpisode(t, show.Next, nil)
		})
	}
}

func TestFinishedSeriesHasNoNextEpisode(t *testing.T) {
	show := fetchScheduleForTest(t, `{"status":"Ended",
		"last_episode_to_air":{"season_number":3,"episode_number":10,"air_date":"2026-06-01"},
		"next_episode_to_air":null}`)
	checkAiredEpisode(t, show.Next, nil)

	today := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	checkAiredEpisode(t, show.upcoming(today, false), nil)
}

func TestEpisodeScheduleExistsWithoutRowsAndMakesItsFolder(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "state")
	a := newAddon(config{AddonToken: testToken, UsenetStateDir: folder}, nil, cinemeta{})
	if a.episodes == nil {
		t.Fatal("episode rows added later never get a schedule")
	}
	a.episodes.shows["tt1"] = showSchedule{TMDBID: 11, CheckedAt: time.Now()}
	a.episodes.save()
	if _, known := newEpisodeSchedule(folder).get("tt1"); !known {
		t.Fatal("a new installation forgets the schedule")
	}
}
