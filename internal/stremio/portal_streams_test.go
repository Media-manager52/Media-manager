package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func admitPortalStream(t *testing.T, tracker *playbackTracker, viewer requestViewer, key, title, agent string) func(int64, bool) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/play", nil)
	request.RemoteAddr = "198.51.100.10:1234"
	if agent != "" {
		request.Header.Set("User-Agent", agent)
	}
	info := playbackInfo{Kind: "movie", Title: title}
	if title != "" {
		info.IMDb = "tt-" + key
	}
	report, status := tracker.admit(key, viewer, info, request, 0, nil)
	if status != 0 {
		t.Fatalf("admit %s status = %d", key, status)
	}
	report(2<<20, false)
	return report
}

func TestPortalStreamsListsOnlyOwnActiveStreams(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }

	liv := requestViewer{ID: "liv", Name: "Liv", Profile: "main"}
	far := requestViewer{ID: "far", Name: "Far", Profile: "main"}
	admitPortalStream(t, tracker, liv, "liv-film", "Frost", "Nuvio/1.0")
	admitPortalStream(t, tracker, liv, "liv-unknown", "", "")
	admitPortalStream(t, tracker, far, "far-film", "Hemmelig", "Stremio/1.0")
	messageReport, status := tracker.admit("liv-message", requestViewer{ID: "liv", Name: "Liv", Profile: "main"},
		playbackInfo{Kind: playbackKindMessage, Title: "Der ses allerede på 1 skærm"}, httptest.NewRequest(http.MethodGet, "/besked", nil), 0, nil)
	if status != 0 {
		t.Fatalf("admit message status = %d", status)
	}
	messageReport(2<<20, false)

	later := now.Add(42 * time.Minute)
	streams := portalStreams(tracker, Viewer{ID: "liv", Name: "Liv"}, later)
	if len(streams) != 2 {
		t.Fatalf("streams = %+v", streams)
	}
	seen := map[string]portalStream{}
	for _, stream := range streams {
		seen[stream.Title] = stream
	}
	frost, ok := seen["Frost"]
	if !ok || frost.Device != "Nuvio" || frost.Playing != "I gang i 42 min" || frost.ID != "liv-film" {
		t.Fatalf("Frost stream = %+v", frost)
	}
	unknown, ok := seen["Ukendt titel"]
	if !ok || unknown.Device != "Ukendt enhed" || unknown.Playing != "I gang i 42 min" {
		t.Fatalf("unknown stream = %+v", unknown)
	}
	if _, leaked := seen["Hemmelig"]; leaked {
		t.Fatalf("another person's stream listed: %+v", streams)
	}
	if _, leaked := seen["Der ses allerede på 1 skærm"]; leaked {
		t.Fatalf("limit message listed as a stream: %+v", streams)
	}
}

func TestPortalStreamsShowsUsageAndStopForm(t *testing.T) {
	f := newPortalFixture(t)
	two := 2
	if _, err := f.viewers.update("Liv", nil, nil, nil, &two, nil, nil); err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: "Liv", Profile: "main"}, "live-1", "Bluey", "Nuvio/1.0")
	response, body := get(t, f.server.URL+"/"+f.liv.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d", response.StatusCode)
	}
	for _, want := range []string{
		`id="streams">Du ser lige nu`,
		"1 af 2 i brug",
		"Bluey",
		"Nuvio",
		"I gang i under 1 min",
		`name="action" value="stream_stop"`,
		`value="live-1"`,
		"Stop",
		"Er du sikker på, at du vil stoppe Bluey?",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
}

func TestPortalStreamStopRefusesForeignSessionAndStopsOwn(t *testing.T) {
	f := newPortalFixture(t)
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: "Liv", Profile: "main"}, "live-liv", "Bluey", "Nuvio/1.0")
	admitPortalStream(t, f.tracker, requestViewer{ID: far.ID, Name: "Far", Profile: "main"}, "live-far", "Hemmelig", "Nuvio/1.0")

	response, _ := f.post(t, f.server.URL, url.Values{"action": {"stream_stop"}, "session": {"live-far"}})
	if response.StatusCode != http.StatusNotFound && response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign stop status = %d", response.StatusCode)
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("foreign stop touched another person's session")
	}
	if found, _ := f.tracker.terminateOwn(f.liv, "live-far"); found {
		t.Fatal("terminateOwn accepted another person's session")
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("terminateOwn touched another person's session")
	}

	response, body := f.post(t, f.server.URL, url.Values{"action": {"stream_stop"}, "session": {"live-liv"}})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("own stop status = %d", response.StatusCode)
	}
	if !strings.Contains(body, "Streamen er stoppet.") || !strings.Contains(body, "Ingen er i gang.") {
		t.Fatal("own stop confirmation or empty state missing")
	}
	if _, ok := f.tracker.session("live-liv"); ok {
		t.Fatal("own stop left the session live")
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("own stop touched another person's session")
	}
}

func TestPortalStopOwnStreamReleasesConcurrentSlot(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tracker := newPlaybackTracker("")
	tracker.now = func() time.Time { return now }
	viewer := Viewer{ID: "liv", Name: "Liv"}
	requestViewer := requestViewer{ID: "liv", Name: "Liv", Profile: "main", MaxConcurrentStreams: 1}
	admitPortalStream(t, tracker, requestViewer, "film-a", "Film A", "Nuvio/1.0")

	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/play", nil)
		r.RemoteAddr = "198.51.100.10:1234"
		return r
	}
	if _, status := tracker.admit("film-b", requestViewer, playbackInfo{Kind: "movie", Title: "Film B", IMDb: "tt-b"}, request(), 0, nil); status != http.StatusTooManyRequests {
		t.Fatalf("second title before stop status = %d, want 429", status)
	}
	if found, _ := tracker.terminateOwn(viewer, "film-a"); !found {
		t.Fatal("own stop did not find the session")
	}
	report, status := tracker.admit("film-b", requestViewer, playbackInfo{Kind: "movie", Title: "Film B", IMDb: "tt-b"}, request(), 0, nil)
	if status != 0 || report == nil {
		t.Fatalf("new play after stop status = %d, want allowed", status)
	}
}

func trackerRowCounts(tracker *playbackTracker) (live, history int) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return len(tracker.sessions), len(tracker.history)
}

func viewerAllows(tracker *playbackTracker, now time.Time, viewer requestViewer, key, title string) bool {
	r := httptest.NewRequest(http.MethodGet, "/play", nil)
	r.RemoteAddr = "198.51.100.10:1234"
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	return tracker.allowsLocked(now, viewer, key, playbackInfo{Kind: "movie", Title: title, IMDb: "tt-" + key}, r)
}

func newStopFixture(t *testing.T) *portalFixture {
	t.Helper()
	f := newPortalFixture(t)
	f.tracker.history = nil
	return f
}

func stopStreamRequest(t *testing.T, f *portalFixture, token, session string) (*http.Response, string) {
	t.Helper()
	return portalPostRoute(t, f.server, token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"stream_stop"}, "session": {session}})
}

func TestPortalStopForeignLinkReturns404WithoutChangingRowsLimitsOrShield(t *testing.T) {
	now := time.Now().UTC()
	f := newStopFixture(t)
	f.tracker.now = func() time.Time { return now }
	one := 1
	liv, err := f.viewers.update("Liv", nil, nil, nil, &one, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if far, err = f.viewers.update("Far", nil, nil, nil, &one, nil, nil); err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: liv.ID, Name: liv.Name, Profile: "main", MaxConcurrentStreams: 1}, "live-liv", "Bluey", "Nuvio/1.0")
	admitPortalStream(t, f.tracker, requestViewer{ID: far.ID, Name: far.Name, Profile: "main", MaxConcurrentStreams: 1}, "live-far", "Hemmelig", "Nuvio/1.0")
	liveRows, historyRows := trackerRowCounts(f.tracker)
	viewerRows := len(f.viewers.list())
	if liveRows != 2 || viewerRows != 2 {
		t.Fatalf("baseline rows live=%d viewers=%d", liveRows, viewerRows)
	}

	response, body := stopStreamRequest(t, f, far.Token, "live-liv")
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign stop status=%d body=%q", response.StatusCode, body)
	}
	if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != liveRows || gotHistory != historyRows {
		t.Fatalf("foreign stop changed rows: live %d->%d history %d->%d", liveRows, gotLive, historyRows, gotHistory)
	}
	if len(f.viewers.list()) != viewerRows {
		t.Fatalf("foreign stop changed viewers: %d->%d", viewerRows, len(f.viewers.list()))
	}
	if _, ok := f.tracker.session("live-liv"); !ok {
		t.Fatal("foreign stop removed the other link's session")
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("foreign stop touched the caller's own session")
	}
	if got := f.tracker.shieldStatus(); !got.Enabled || !got.Active || got.LiveStreams != 2 {
		t.Fatalf("foreign stop changed shield: %+v", got)
	}
	if viewerAllows(f.tracker, now, requestViewer{ID: liv.ID, Name: liv.Name, Profile: "main", MaxConcurrentStreams: 1}, "next-liv", "Next Liv") {
		t.Fatal("foreign stop released the other link's concurrent slot")
	}
	if viewerAllows(f.tracker, now, requestViewer{ID: far.ID, Name: far.Name, Profile: "main", MaxConcurrentStreams: 1}, "next-far", "Next Far") {
		t.Fatal("foreign stop changed the caller's concurrent limit state")
	}
}

func TestPortalStopOwnStreamReleasesOnlyOwnLimitAndKeepsShieldGrace(t *testing.T) {
	now := time.Now().UTC()
	f := newStopFixture(t)
	f.tracker.now = func() time.Time { return now }
	one := 1
	liv, err := f.viewers.update("Liv", nil, nil, nil, &one, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if far, err = f.viewers.update("Far", nil, nil, nil, &one, nil, nil); err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: liv.ID, Name: liv.Name, Profile: "main", MaxConcurrentStreams: 1}, "live-liv", "Bluey", "Nuvio/1.0")
	admitPortalStream(t, f.tracker, requestViewer{ID: far.ID, Name: far.Name, Profile: "main", MaxConcurrentStreams: 1}, "live-far", "Hemmelig", "Nuvio/1.0")
	liveRows, historyRows := trackerRowCounts(f.tracker)

	response, body := stopStreamRequest(t, f, liv.Token, "live-liv")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Streamen er stoppet.") {
		t.Fatalf("own stop status=%d body=%q", response.StatusCode, body)
	}
	if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != liveRows-1 || gotHistory != historyRows+1 {
		t.Fatalf("own stop rows: live %d->%d history %d->%d", liveRows, gotLive, historyRows, gotHistory)
	}
	if _, ok := f.tracker.session("live-liv"); ok {
		t.Fatal("own stop left the stopped session live")
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("own stop touched the other link's session")
	}
	if got := f.tracker.shieldStatus(); !got.Enabled || !got.Active || got.LiveStreams != 1 {
		t.Fatalf("shield after own stop = %+v", got)
	}
	if !viewerAllows(f.tracker, now, requestViewer{ID: liv.ID, Name: liv.Name, Profile: "main", MaxConcurrentStreams: 1}, "next-liv", "Next Liv") {
		t.Fatal("own stop did not release the caller's concurrent slot")
	}
	if viewerAllows(f.tracker, now, requestViewer{ID: far.ID, Name: far.Name, Profile: "main", MaxConcurrentStreams: 1}, "next-far", "Next Far") {
		t.Fatal("own stop changed the other link's concurrent limit state")
	}

	// Playback Shield stays paused while the other link keeps playing, then
	// waits the normal grace period after the last stream is stopped.
	shieldNow := now
	stops := 0
	var lastStop time.Time
	gate := &trackerShield{
		liveStreams: f.tracker.liveCount,
		enabled:     func() bool { return true },
		now:         func() time.Time { return shieldNow },
		sleep: func(_ context.Context, d time.Duration) bool {
			shieldNow = shieldNow.Add(d)
			if stops == 0 {
				lastStop = shieldNow
				resp, stopBody := stopStreamRequest(t, f, far.Token, "live-far")
				if resp.StatusCode != http.StatusOK || !strings.Contains(stopBody, "Streamen er stoppet.") {
					t.Fatalf("last stream stop status=%d body=%q", resp.StatusCode, stopBody)
				}
			}
			stops++
			return true
		},
		grace: playbackShieldGrace,
		poll:  playbackShieldPoll,
	}
	if got := gate.status(); !got.Active || got.LiveStreams != 1 {
		t.Fatalf("shield before last stop = %+v", got)
	}
	if !gate.wait(context.Background(), time.Time{}) {
		t.Fatal("shield gate did not resume")
	}
	if stops == 0 {
		t.Fatal("shield gate never waited")
	}
	if got := shieldNow.Sub(lastStop); got != playbackShieldGrace {
		t.Fatalf("shield resumed %v after last stop, want %v", got, playbackShieldGrace)
	}
	if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != 0 || gotHistory != historyRows+2 {
		t.Fatalf("after last stop rows: live %d history %d", gotLive, gotHistory)
	}
	if got := f.tracker.shieldStatus(); got.Active || got.LiveStreams != 0 || !got.Enabled {
		t.Fatalf("shield after last stop = %+v", got)
	}
}

// Gap fix: Min side used to answer 404 when a stop request repeated an
// already-ended stream id (for example after a double tap). The same link now
// gets an idempotent success; another link's id still gets 404.
func TestPortalStopEndedStreamIsIdempotentGapFix(t *testing.T) {
	now := time.Now().UTC()
	f := newStopFixture(t)
	f.tracker.now = func() time.Time { return now }
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: f.liv.Name, Profile: "main"}, "live-liv", "Bluey", "Nuvio/1.0")
	liveRows, historyRows := trackerRowCounts(f.tracker)

	response, body := stopStreamRequest(t, f, f.liv.Token, "live-liv")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Streamen er stoppet.") {
		t.Fatalf("first stop status=%d body=%q", response.StatusCode, body)
	}
	if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != liveRows-1 || gotHistory != historyRows+1 {
		t.Fatalf("first stop rows: live %d->%d history %d->%d", liveRows, gotLive, historyRows, gotHistory)
	}

	response, body = stopStreamRequest(t, f, far.Token, "live-liv")
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign ended stop status=%d body=%q", response.StatusCode, body)
	}

	response, body = stopStreamRequest(t, f, f.liv.Token, "live-liv")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Streamen er stoppet.") || !strings.Contains(body, "Ingen er i gang.") {
		t.Fatalf("repeated stop status=%d body=%q", response.StatusCode, body)
	}
	if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != liveRows-1 || gotHistory != historyRows+1 {
		t.Fatalf("repeated stop changed rows: live %d->%d history %d->%d", liveRows, gotLive, historyRows, gotHistory)
	}
	if got := f.tracker.shieldStatus(); got.Active || got.LiveStreams != 0 {
		t.Fatalf("repeated stop changed shield: %+v", got)
	}

	// A short stream leaves no history row; its repeated stop is still an
	// idempotent success for the same link and 404 for another link.
	req := httptest.NewRequest(http.MethodGet, "/play", nil)
	req.RemoteAddr = "198.51.100.10:1234"
	report, status := f.tracker.admit("live-small", requestViewer{ID: f.liv.ID, Name: f.liv.Name, Profile: "main"}, playbackInfo{Kind: "movie", Title: "Short"}, req, 0, nil)
	if status != 0 {
		t.Fatalf("admit short status = %d", status)
	}
	report(512, false)
	for attempt := 0; attempt < 2; attempt++ {
		response, body = stopStreamRequest(t, f, f.liv.Token, "live-small")
		if response.StatusCode != http.StatusOK || !strings.Contains(body, "Streamen er stoppet.") {
			t.Fatalf("short stop %d status=%d body=%q", attempt, response.StatusCode, body)
		}
		if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != 0 || gotHistory != historyRows+1 {
			t.Fatalf("short stop %d changed rows: live %d history %d", attempt, gotLive, gotHistory)
		}
	}
	response, body = stopStreamRequest(t, f, far.Token, "live-small")
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign short stop status=%d body=%q", response.StatusCode, body)
	}
}

func TestPortalExpiredGuestPassCannotStopAnyStream(t *testing.T) {
	now := time.Now().UTC()
	f := newStopFixture(t)
	f.tracker.now = func() time.Time { return now }
	soon := time.Now().Add(time.Hour)
	guest, err := f.viewers.add("Gæst", "kids", &soon)
	if err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: f.liv.Name, Profile: "main"}, "live-liv", "Bluey", "Nuvio/1.0")
	admitPortalStream(t, f.tracker, requestViewer{ID: guest.ID, Name: guest.Name, Profile: "kids"}, "live-guest", "Frost", "Nuvio/1.0")
	past := time.Now().Add(-time.Minute)
	if _, err := f.viewers.update("Gæst", nil, nil, nil, nil, nil, &past); err != nil {
		t.Fatal(err)
	}
	liveRows, historyRows := trackerRowCounts(f.tracker)
	viewerRows := len(f.viewers.list())
	if liveRows != 2 || viewerRows != 2 {
		t.Fatalf("baseline rows live=%d viewers=%d", liveRows, viewerRows)
	}

	for _, session := range []string{"live-guest", "live-liv"} {
		response, _ := stopStreamRequest(t, f, guest.Token, session)
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("expired guest stop %s status=%d", session, response.StatusCode)
		}
		if gotLive, gotHistory := trackerRowCounts(f.tracker); gotLive != liveRows || gotHistory != historyRows {
			t.Fatalf("expired guest stop %s changed rows: live %d->%d history %d->%d", session, liveRows, gotLive, historyRows, gotHistory)
		}
		if len(f.viewers.list()) != viewerRows {
			t.Fatalf("expired guest stop %s changed viewers: %d->%d", session, viewerRows, len(f.viewers.list()))
		}
		if got := f.tracker.shieldStatus(); !got.Active || got.LiveStreams != 2 {
			t.Fatalf("expired guest stop %s changed shield: %+v", session, got)
		}
	}
	if _, ok := f.tracker.session("live-guest"); !ok {
		t.Fatal("expired guest stop removed the guest's live session")
	}
	if _, ok := f.tracker.session("live-liv"); !ok {
		t.Fatal("expired guest stop removed another link's live session")
	}
}
