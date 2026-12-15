package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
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
	if csp := response.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") || !strings.Contains(csp, "script-src 'sha256-"+portalScriptHash+"'") || strings.Contains(csp, "script-src 'unsafe-inline'") {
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

func TestPortalContinueListsUnfinishedRecentTitles(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{ViewerID: "liv", Viewer: "Liv", Title: "Frost", Year: 2013, IMDb: "tt1", SizeBytes: 100, PositionBytes: 36, DurationSeconds: 7080, LastActivity: now.Add(-time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Frost", Year: 2013, IMDb: "tt1", SizeBytes: 100, PositionBytes: 10, DurationSeconds: 7080, LastActivity: now.Add(-5 * time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Bluey", Season: 2, Episode: 3, IMDb: "tt2", SizeBytes: 100, PositionBytes: 50, DurationSeconds: 600, LastActivity: now.Add(-26 * time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Færdig", IMDb: "tt3", SizeBytes: 100, PositionBytes: 95, DurationSeconds: 6000, LastActivity: now.Add(-2 * time.Hour)},
		{ViewerID: "other", Viewer: "Far", Title: "Hemmelig", IMDb: "tt4", SizeBytes: 100, PositionBytes: 10, DurationSeconds: 6000, LastActivity: now.Add(-time.Hour)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Gammel", IMDb: "tt5", SizeBytes: 100, PositionBytes: 10, DurationSeconds: 6000, LastActivity: now.AddDate(0, 0, -40)},
		{ViewerID: "liv", Viewer: "Liv", Title: "Uden fremskridt", IMDb: "tt6", SizeBytes: 100, PositionBytes: 0, DurationSeconds: 6000, LastActivity: now.Add(-time.Hour)},
	}
	items := portalContinueItems(tracker, Viewer{ID: "liv", Name: "Liv"}, now)
	if len(items) != 2 {
		t.Fatalf("continue = %+v", items)
	}
	if items[0].Title != "Frost" || items[0].Detail != "(2013)" || items[0].Progress != "42 min af 1 t 58 min" {
		t.Fatalf("first = %+v", items[0])
	}
	if items[1].Title != "Bluey" || items[1].Detail != "sæson 2, afsnit 3" || items[1].Progress != "5 min af 10 min" {
		t.Fatalf("second = %+v", items[1])
	}
}

func TestPortalContinueSectionShowsProgress(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	now := time.Now()
	tracker.history = []PlaybackSession{{
		RecordID: "rec-frost", ViewerID: liv.ID, Viewer: "Liv", Profile: "main", Kind: "movie", Title: "Frost", Year: 2013, IMDb: "tt2294629",
		SizeBytes: 100, PositionBytes: 36, DurationSeconds: 7080, LastActivity: now.Add(-time.Hour),
	}}
	request := httptest.NewRequest(http.MethodGet, "https://kids.example.test/"+liv.Token+"/min-side", nil)
	recorder := httptest.NewRecorder()
	servePortal(recorder, request, viewers, tracker, liv, &addon{cfg: config{PublicBaseURL: "https://kids.example.test"}}, liv.Token)
	body := recorder.Body.String()
	for _, want := range []string{"Fortsæt hvor du slap", "Frost", "42 min af 1 t 58 min"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
}

type fakeSupport struct {
	reports []SupportReport
	actions []SupportAction
	replies []string
	limit   bool
}

func (f *fakeSupport) Report(_ context.Context, report SupportReport) (string, error) {
	if f.limit {
		return "", ErrSupportLimit
	}
	f.reports = append(f.reports, report)
	return "ticket-1", nil
}

func (f *fakeSupport) AddAction(_ context.Context, _ string, action SupportAction, reply string) error {
	f.actions = append(f.actions, action)
	f.replies = append(f.replies, reply)
	return nil
}

func (f *fakeSupport) ForViewer(_ context.Context, viewerID, _, _ string) ([]SupportStatus, error) {
	var out []SupportStatus
	for _, r := range f.reports {
		if r.ViewerID == viewerID {
			out = append(out, SupportStatus{Title: r.Title, Category: r.Category, Status: "resolved", Reply: "Rettet nu", CreatedAt: time.Now()})
		}
	}
	return out, nil
}

func TestPortalReportUsesTheServersOwnRecord(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	support := &fakeSupport{}
	viewers.support = support
	liv, _ := viewers.add("Liv", "kids", nil)
	tracker := newPlaybackTracker("")
	now := time.Now()
	tracker.history = []PlaybackSession{
		{RecordID: "rec-liv", ViewerID: liv.ID, Viewer: "Liv", Profile: "kids", Title: "Frost", Release: "Frost.2013.DANiSH.1080p", Source: "Usenet", Address: "203.0.113.9", LastActivity: now},
		{RecordID: "rec-far", ViewerID: "someone-else", Viewer: "Far", Profile: "main", Title: "Hemmelig", LastActivity: now},
	}
	post := func(form url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "https://kids.example.test/"+liv.Token+"/min-side", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://kids.example.test")
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, tracker, liv, &addon{cfg: config{PublicBaseURL: "https://kids.example.test"}}, liv.Token)
		return recorder
	}
	recorder := post(url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {"danish_audio"}, "message": {"Kun engelsk"}})
	body := recorder.Body.String()
	if recorder.Code != http.StatusOK || !strings.Contains(body, "Tak! Vi har fået din besked om Frost") || len(support.reports) != 1 {
		t.Fatalf("report not filed: %d %d reports", recorder.Code, len(support.reports))
	}
	got := support.reports[0]
	if got.Telemetry["release"] != "Frost.2013.DANiSH.1080p" || got.Telemetry["address"] != nil || got.Message != "Kun engelsk" || got.Profile != "kids" {
		t.Fatalf("report = %+v", got)
	}
	if !strings.Contains(body, "Dine sager") || !strings.Contains(body, "Rettet nu") {
		t.Fatal("own cases not shown")
	}
	// Another person's playback is not found (404); unknown categories keep
	// the page error, and neither files a report.
	foreign := post(url.Values{"action": {"report"}, "session": {"rec-far"}, "category": {"other"}})
	if foreign.Code != http.StatusNotFound || !strings.Contains(foreign.Body.String(), "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign report status=%d body=%s", foreign.Code, foreign.Body)
	}
	bad := post(url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {"hack"}})
	if bad.Code != http.StatusOK || !strings.Contains(bad.Body.String(), `class="bad"`) {
		t.Fatalf("refused report accepted: %d %s", bad.Code, bad.Body)
	}
	if len(support.reports) != 1 {
		t.Fatalf("reports = %d", len(support.reports))
	}
	support.limit = true
	if body := post(url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {"stutters"}}).Body.String(); !strings.Contains(body, "mange beskeder i dag") {
		t.Fatal("limit not explained")
	}
}

func TestPortalReportStartsAutomaticLanguageOrStartCheck(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	viewers.support = &fakeSupport{}
	liv, _ := viewers.add("Liv", "kids", nil)
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{{
		RecordID: "rec-liv", ViewerID: liv.ID, Viewer: "Liv", Profile: "kids", Kind: "movie", Title: "Frost", IMDb: "tt2294629",
		Release: "Frost.2013.ENGLISH.1080p", Source: "Usenet", LastActivity: time.Now().UTC(),
	}}
	type started struct {
		ticketID string
		report   SupportReport
	}
	startedChecks := make(chan started, 1)
	viewers.healSupport = func(_ context.Context, report SupportReport, ticketID string, _ *addon) {
		startedChecks <- started{ticketID: ticketID, report: report}
	}
	post := func(category string) {
		form := url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {category}}
		request := httptest.NewRequest(http.MethodPost, "https://kids.example.test/"+liv.Token+"/min-side", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.Header.Set("Origin", "https://kids.example.test")
		request.Header.Set("Referer", "https://kids.example.test/"+liv.Token+"/min-side")
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, tracker, liv, &addon{cfg: config{PublicBaseURL: "https://kids.example.test"}}, liv.Token)
	}
	post("wont_start")
	select {
	case check := <-startedChecks:
		if check.ticketID != "ticket-1" || check.report.Category != "wont_start" {
			t.Fatalf("started = %+v", check)
		}
	case <-time.After(time.Second):
		t.Fatal("the automatic check was not started")
	}
	post("wrong_language")
	select {
	case check := <-startedChecks:
		if check.report.Category != "wrong_language" {
			t.Fatalf("started = %+v", check)
		}
	case <-time.After(time.Second):
		t.Fatal("the language check was not started")
	}
}

func TestPortalWeekCountsOwnSessionsAndTopThreeTitles(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, copenhagen)
	tracker := newPlaybackTracker("")
	inWeek := aWeekSession("liv", "Liv", "Bluey", 1200, now.Add(-time.Hour))
	tracker.history = []PlaybackSession{
		inWeek,
		aWeekSession("liv", "Liv", "Bluey", 1200, now.Add(-2*time.Hour)),
		aWeekSession("liv", "Liv", "Bluey", 1200, now.Add(-3*time.Hour)),
		aWeekSession("liv", "Liv", "Frost", 1800, now.Add(-4*time.Hour)),
		aWeekSession("liv", "Liv", "Frost", 1800, now.Add(-5*time.Hour)),
		aWeekSession("liv", "Liv", "Barnaby", 900, now.Add(-6*time.Hour)),
		aWeekSession("liv", "Liv", "Zebra", 600, now.Add(-7*time.Hour)),
		aWeekSession("other", "Far", "Hemmelig", 3600, now.Add(-time.Hour)),
		aWeekSession("liv", "Liv", "Sidste uge", 3600, weekStart(now).Add(-time.Minute)),
		{ViewerID: "liv", Viewer: "Liv", Title: "Fejlet", DurationSeconds: 3600, PositionBytes: 100, SizeBytes: 100, StartedAt: now.Add(-time.Hour), LastActivity: now, State: "failed"},
	}
	week := portalWeekSummary(tracker, Viewer{ID: "liv", Name: "Liv"}, now)
	if week.Watched != "2 t 25 min" {
		t.Fatalf("watched = %q", week.Watched)
	}
	want := []portalWeekTitle{{"Bluey", "3 gange"}, {"Frost", "2 gange"}, {"Barnaby", "1 gang"}}
	if len(week.Titles) != len(want) {
		t.Fatalf("titles = %+v", week.Titles)
	}
	for i := range want {
		if week.Titles[i] != want[i] {
			t.Fatalf("titles[%d] = %+v, want %+v", i, week.Titles[i], want[i])
		}
	}
}

func aWeekSession(viewerID, name, title string, duration float64, at time.Time) PlaybackSession {
	return PlaybackSession{
		ViewerID: viewerID, Viewer: name, Title: title, StartedAt: at, LastActivity: at,
		DurationSeconds: duration, PositionBytes: 100, SizeBytes: 100,
	}
}

func TestPortalShowsDinUgeBox(t *testing.T) {
	f := newPortalFixture(t)
	f.tracker.history = []PlaybackSession{
		aWeekSession(f.liv.ID, f.liv.Name, "Frost", 3600, time.Now().Add(-time.Hour)),
		aWeekSession("other", "Far", "Hemmelig", 3600, time.Now().Add(-time.Hour)),
	}
	response, body := get(t, f.server.URL+"/"+f.liv.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, want := range []string{"Din uge", "1 t", "Frost", "1 gang"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "Hemmelig") {
		t.Fatal("page leaks another person's title")
	}
}

func TestPortalHistoryShowsTenOwnPlaysFiveCollapsedWithProgressAndReport(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	previous := portalNow
	portalNow = func() time.Time { return now }
	defer func() { portalNow = previous }()
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{
		{RecordID: "rec-1", ViewerID: liv.ID, Viewer: "Liv", Title: "Frost", Year: 2013, IMDb: "tt1", SizeBytes: 100, PositionBytes: 36, DurationSeconds: 7080, LastActivity: now.Add(-time.Hour)},
		{RecordID: "rec-other", ViewerID: other.ID, Viewer: "Far", Title: "Hemmelig", IMDb: "tt9", SizeBytes: 100, PositionBytes: 50, DurationSeconds: 600, LastActivity: now.Add(-time.Hour)},
		{RecordID: "rec-old", ViewerID: liv.ID, Viewer: "Liv", Title: "Gammel", IMDb: "tt8", LastActivity: now.AddDate(0, 0, -40)},
	}
	for i := 2; i <= 12; i++ {
		tracker.history = append(tracker.history, PlaybackSession{
			RecordID: "rec-" + strconv.Itoa(i), ViewerID: liv.ID, Viewer: "Liv", Title: "Titel " + strconv.Itoa(i),
			IMDb: "tt" + strconv.Itoa(i), SizeBytes: 100, PositionBytes: 10, DurationSeconds: 600, LastActivity: now.Add(-time.Duration(i) * time.Hour),
		})
	}
	request := httptest.NewRequest(http.MethodGet, "https://kids.example.test/"+liv.Token+"/min-side", nil)
	recorder := httptest.NewRecorder()
	support := &fakeSupport{}
	viewers.support = support
	profile := &addon{cfg: config{PublicBaseURL: "https://kids.example.test"}}
	servePortal(recorder, request, viewers, tracker, liv, profile, liv.Token)
	body := recorder.Body.String()
	for _, want := range []string{
		`id="historik">Historik`, "Så langt kom du: 42 min af 1 t 58 min", "i dag", "Vis flere",
		"Rapportér problem", `name="action" value="report"`, `value="rec-1"`,
		"https://images.metahub.space/poster/medium/tt1/img",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
	historyStart := strings.Index(body, `<section aria-labelledby="historik">`)
	historyEnd := strings.Index(body[historyStart:], "</section>")
	if historyStart < 0 || historyEnd < 0 {
		t.Fatal("history card is missing")
	}
	historyHTML := body[historyStart : historyStart+historyEnd]
	for _, leak := range []string{"Hemmelig", "Gammel", "Titel 11", "Titel 12"} {
		if strings.Contains(historyHTML, leak) {
			t.Fatalf("history leaks %q", leak)
		}
	}
	items := portalHistoryItems(tracker, liv, now)
	if len(items) != portalHistoryMax {
		t.Fatalf("history items = %d, want %d", len(items), portalHistoryMax)
	}
	view := portalHistoryView(tracker, liv, now)
	if len(view.Items) != portalHistoryShown || len(view.More) != portalHistoryShown {
		t.Fatalf("collapsed history = %d + %d", len(view.Items), len(view.More))
	}

	// The history card's report button uses the same server-recorded flow.
	tracker.history[0].Release = "Frost.2013.DANiSH.1080p"
	form := url.Values{"action": {"report"}, "session": {"rec-1"}, "category": {"danish_audio"}}
	post := httptest.NewRequest(http.MethodPost, "https://kids.example.test/"+liv.Token+"/min-side", strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", "https://kids.example.test")
	postRecorder := httptest.NewRecorder()
	servePortal(postRecorder, post, viewers, tracker, liv, profile, liv.Token)
	if !strings.Contains(postRecorder.Body.String(), "Tak! Vi har fået din besked om Frost") {
		t.Fatal("report from history was not filed")
	}
	if len(support.reports) != 1 || support.reports[0].Title != "Frost" || support.reports[0].Telemetry["release"] != "Frost.2013.DANiSH.1080p" {
		t.Fatalf("report context = %+v", support.reports)
	}
}

func TestPortalHistoryPercentAndEmptyAndErrorStates(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	liv := Viewer{ID: "liv", Name: "Liv"}
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{{
		RecordID: "rec-pct", ViewerID: "liv", Viewer: "Liv", Title: "Bluey", IMDb: "tt2",
		SizeBytes: 100, PositionBytes: 36, LastActivity: now.Add(-26 * time.Hour),
	}}
	items := portalHistoryItems(tracker, liv, now)
	if len(items) != 1 || items[0].Progress != "36 % set" || items[0].When != "i går" {
		t.Fatalf("history item = %+v", items)
	}
	empty := portalHistoryView(newPlaybackTracker(""), liv, now)
	if len(empty.Items) != 0 || len(empty.More) != 0 {
		t.Fatalf("empty history = %+v", empty)
	}

	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	saved, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	profile := &addon{cfg: config{PublicBaseURL: "https://kids.example.test"}}
	render := func(tracker *playbackTracker) string {
		request := httptest.NewRequest(http.MethodGet, "https://kids.example.test/"+saved.Token+"/min-side", nil)
		recorder := httptest.NewRecorder()
		servePortal(recorder, request, viewers, tracker, saved, profile, saved.Token)
		return recorder.Body.String()
	}
	body := render(newPlaybackTracker(""))
	if !strings.Contains(body, `id="historik">Historik`) || !strings.Contains(body, "Du har ikke set noget de sidste 30 dage.") || strings.Contains(body, "Vis flere") {
		t.Fatal("empty history state is wrong")
	}
	errorBody := render(nil)
	if !strings.Contains(errorBody, `role="alert"`) || !strings.Contains(errorBody, "Kunne ikke hente din historik lige nu") {
		t.Fatal("history error state is missing")
	}
}

func TestPortalHistoryIsScopedToTheTokenOwnerIncludingGuestPass(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	guest, err := viewers.add("Gæst", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(24 * time.Hour)
	if _, err := viewers.update("Gæst", nil, nil, nil, nil, nil, &end); err != nil {
		t.Fatal(err)
	}
	other, err := viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	now := time.Now()
	tracker.history = []PlaybackSession{
		{RecordID: "rec-guest", ViewerID: guest.ID, Viewer: "Gæst", Title: "Gæstefilm", IMDb: "tt1", SizeBytes: 100, PositionBytes: 50, DurationSeconds: 600, LastActivity: now.Add(-time.Hour)},
		{RecordID: "rec-far", ViewerID: other.ID, Viewer: "Far", Title: "Fars film", IMDb: "tt2", SizeBytes: 100, PositionBytes: 50, DurationSeconds: 600, LastActivity: now.Add(-time.Hour)},
	}
	server := newPortalTestServer(t, viewers, tracker, &addon{cfg: config{}})
	response, guestBody := get(t, server.URL+"/"+guest.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK || !strings.Contains(guestBody, "Gæstefilm") || strings.Contains(guestBody, "Fars film") {
		t.Fatalf("guest history scoping failed: status %d", response.StatusCode)
	}
	response, otherBody := get(t, server.URL+"/"+other.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK || !strings.Contains(otherBody, "Fars film") || strings.Contains(otherBody, "Gæstefilm") {
		t.Fatalf("other viewer history scoping failed: status %d", response.StatusCode)
	}
	if response, _ := get(t, server.URL+"/not-a-real-token/"+portalSegment); response.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown token status %d", response.StatusCode)
	}
}
