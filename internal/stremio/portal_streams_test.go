package stremio

import (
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
