package stremio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Mutating Min side routes added recently: stop-stream (stream_stop), Min
// liste add/remove/reorder (watch_add/watch_remove; re-adding moves a title
// first) and problem report create (report). Add every new mutating portal
// route to the table below.
func portalPostRoute(t *testing.T, server *httptest.Server, token string, headers map[string]string, form url.Values) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, server.URL+"/"+token+"/"+portalSegment, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

type portalMutationCase struct {
	name  string
	form  url.Values
	setup func(t *testing.T, f *portalFixture)
	state func(t *testing.T, f *portalFixture) string
	check func(t *testing.T, f *portalFixture)
}

func portalMutationCases() []portalMutationCase {
	seedFrost := func(t *testing.T, f *portalFixture) {
		if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt2294629", Kind: "movie", Title: "Frost"}); err != nil {
			t.Fatal(err)
		}
	}
	seedTwo := func(t *testing.T, f *portalFixture) {
		if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt0000002", Kind: "movie", Title: "Bluey"}); err != nil {
			t.Fatal(err)
		}
		if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt2294629", Kind: "movie", Title: "Frost"}); err != nil {
			t.Fatal(err)
		}
	}
	liveStream := func(t *testing.T, f *portalFixture) {
		admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: "Liv", Profile: "main"}, "live-liv", "Bluey", "Nuvio/1.0")
	}
	watchState := func(f *portalFixture) string {
		return strings.Join(f.watchlist.order(f.liv.ID), ",") + fmt.Sprintf("|calls=%d", f.watchlist.mutationCalls())
	}
	return []portalMutationCase{
		{
			name: "stop-stream", form: url.Values{"action": {"stream_stop"}, "session": {"live-liv"}},
			setup: liveStream,
			state: func(t *testing.T, f *portalFixture) string {
				_, ok := f.tracker.session("live-liv")
				return fmt.Sprintf("live=%v", ok)
			},
			check: func(t *testing.T, f *portalFixture) {
				if _, ok := f.tracker.session("live-liv"); ok {
					t.Fatal("own stream was not stopped")
				}
			},
		},
		{
			name: "Min liste add", form: url.Values{"action": {"watch_add"}, "imdb": {"tt2294629"}},
			state: func(t *testing.T, f *portalFixture) string { return watchState(f) },
			check: func(t *testing.T, f *portalFixture) {
				if !f.watchlist.has(f.liv.ID, "tt2294629") {
					t.Fatal("title was not added to Min liste")
				}
			},
		},
		{
			name: "Min liste remove", form: url.Values{"action": {"watch_remove"}, "imdb": {"tt2294629"}},
			setup: seedFrost,
			state: func(t *testing.T, f *portalFixture) string { return watchState(f) },
			check: func(t *testing.T, f *portalFixture) {
				if f.watchlist.has(f.liv.ID, "tt2294629") {
					t.Fatal("title was not removed from Min liste")
				}
			},
		},
		{
			name: "Min liste reorder", form: url.Values{"action": {"watch_add"}, "imdb": {"tt0000002"}},
			setup: seedTwo,
			state: func(t *testing.T, f *portalFixture) string { return watchState(f) },
			check: func(t *testing.T, f *portalFixture) {
				if got := strings.Join(f.watchlist.order(f.liv.ID), ","); got != "tt0000002,tt2294629" {
					t.Fatalf("reorder = %s", got)
				}
			},
		},
		{
			name: "problem report", form: url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {"danish_audio"}, "message": {"Kun engelsk"}},
			state: func(t *testing.T, f *portalFixture) string {
				return fmt.Sprintf("reports=%d|calls=%d", len(f.support.reportsCopy()), f.support.calls())
			},
			check: func(t *testing.T, f *portalFixture) {
				reports := f.support.reportsCopy()
				if len(reports) != 1 || reports[0].ViewerID != f.liv.ID || reports[0].Title != "Frost" {
					t.Fatalf("reports = %+v", reports)
				}
			},
		},
	}
}

func TestPortalMutatingRoutesRejectMissingOrWrongCSRF(t *testing.T) {
	variants := []struct {
		name    string
		headers map[string]string
	}{
		{"missing origin and fetch headers", nil},
		{"wrong origin", map[string]string{"Origin": "https://evil.example"}},
		{"wrong sec-fetch-site", map[string]string{"Sec-Fetch-Site": "same-site"}},
	}
	for _, action := range portalMutationCases() {
		for _, variant := range variants {
			t.Run(action.name+"/"+variant.name, func(t *testing.T) {
				f := newPortalFixture(t)
				if action.setup != nil {
					action.setup(t, f)
				}
				before := action.state(t, f)
				response, _ := portalPostRoute(t, f.server, f.liv.Token, variant.headers, action.form)
				if response.StatusCode != http.StatusForbidden {
					t.Fatalf("status=%d want %d", response.StatusCode, http.StatusForbidden)
				}
				if after := action.state(t, f); after != before {
					t.Fatalf("state changed on rejected CSRF request: before=%s after=%s", before, after)
				}
			})
		}
	}
}

func TestPortalMutatingRoutesRejectUnauthenticatedRequest(t *testing.T) {
	for _, action := range portalMutationCases() {
		t.Run(action.name, func(t *testing.T) {
			f := newPortalFixture(t)
			if action.setup != nil {
				action.setup(t, f)
			}
			before := action.state(t, f)
			response, _ := portalPostRoute(t, f.server, "unknown-viewer-token", map[string]string{"Origin": f.server.URL}, action.form)
			if response.StatusCode != http.StatusNotFound {
				t.Fatalf("status=%d want %d", response.StatusCode, http.StatusNotFound)
			}
			if after := action.state(t, f); after != before {
				t.Fatalf("state changed on unauthenticated request: before=%s after=%s", before, after)
			}
		})
	}
}

func TestPortalMutatingRoutesAcceptOwnSameOriginRequest(t *testing.T) {
	for _, action := range portalMutationCases() {
		t.Run(action.name, func(t *testing.T) {
			f := newPortalFixture(t)
			if action.setup != nil {
				action.setup(t, f)
			}
			response, body := portalPostRoute(t, f.server, f.liv.Token, map[string]string{"Origin": f.server.URL}, action.form)
			if response.StatusCode != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.StatusCode, body)
			}
			action.check(t, f)
		})
	}
}

func TestPortalMinSideDanishOkMessages(t *testing.T) {
	f := newPortalFixture(t)
	response, body := portalPostRoute(t, f.server, f.liv.Token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"watch_add"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Frost er gemt på Min liste.") {
		t.Fatalf("add status=%d body=%s", response.StatusCode, body)
	}
	response, body = portalPostRoute(t, f.server, f.liv.Token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"watch_remove"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Fjernet fra Min liste.") {
		t.Fatalf("remove status=%d body=%s", response.StatusCode, body)
	}
	response, body = portalPostRoute(t, f.server, f.liv.Token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"report"}, "session": {"rec-liv"}, "category": {"danish_audio"}})
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Tak! Vi har fået din besked om Frost.") {
		t.Fatalf("report status=%d body=%s", response.StatusCode, body)
	}
}

func TestPortalStopStreamForeignSessionReturns404WithoutChange(t *testing.T) {
	f := newPortalFixture(t)
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	admitPortalStream(t, f.tracker, requestViewer{ID: f.liv.ID, Name: "Liv", Profile: "main"}, "live-liv", "Bluey", "Nuvio/1.0")
	admitPortalStream(t, f.tracker, requestViewer{ID: far.ID, Name: "Far", Profile: "main"}, "live-far", "Frost", "Nuvio/1.0")
	response, body := portalPostRoute(t, f.server, far.Token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"stream_stop"}, "session": {"live-liv"}})
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign stop status=%d body=%q", response.StatusCode, body)
	}
	if _, ok := f.tracker.session("live-liv"); !ok {
		t.Fatal("foreign stop touched Liv's stream")
	}
	if _, ok := f.tracker.session("live-far"); !ok {
		t.Fatal("foreign stop touched Far's own stream")
	}
}

// Gap fix: another viewer's playback report used to render a 200 page error;
// it is now a 404 and never reaches the support backend.
func TestPortalProblemReportForeignSessionReturns404GapFix(t *testing.T) {
	f := newPortalFixture(t)
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, body := portalPostRoute(t, f.server, far.Token, map[string]string{"Origin": f.server.URL}, url.Values{
		"action": {"report"}, "session": {"rec-liv"}, "category": {"danish_audio"}, "message": {"Kun engelsk"},
	})
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Den afspilning kunne ikke findes.") {
		t.Fatalf("foreign report status=%d body=%q", response.StatusCode, body)
	}
	if got := f.support.calls(); got != 0 {
		t.Fatalf("foreign report reached support backend %d times", got)
	}
	if got := len(f.support.reportsCopy()); got != 0 {
		t.Fatalf("foreign report created %d reports", got)
	}
}

// Gap fix: removing a title that is not on the caller's own list (for example
// a title on another viewer's list) used to answer 200 with a removal
// confirmation; it is now 404 and leaves every list unchanged.
func TestPortalMinListeRemoveMissingOrForeignTitleReturns404GapFix(t *testing.T) {
	f := newPortalFixture(t)
	far, err := f.viewers.add("Far", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.watchlist.Add(context.Background(), f.liv.ID, WatchItem{IMDb: "tt2294629", Kind: "movie", Title: "Frost"}); err != nil {
		t.Fatal(err)
	}
	response, body := portalPostRoute(t, f.server, far.Token, map[string]string{"Origin": f.server.URL}, url.Values{"action": {"watch_remove"}, "imdb": {"tt2294629"}})
	if response.StatusCode != http.StatusNotFound || !strings.Contains(body, "Titlen står ikke på din liste.") {
		t.Fatalf("foreign remove status=%d body=%q", response.StatusCode, body)
	}
	if !f.watchlist.has(f.liv.ID, "tt2294629") {
		t.Fatal("foreign remove changed Liv's list")
	}
	if got := f.watchlist.count(far.ID); got != 0 {
		t.Fatalf("foreign remove changed Far's list: %d", got)
	}
}

func TestSamePortalOriginCSRFGuard(t *testing.T) {
	request := func(headers map[string]string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "http://media-manager.test/token/min-side", nil)
		for key, value := range headers {
			r.Header.Set(key, value)
		}
		return r
	}
	cases := []struct {
		name    string
		headers map[string]string
		want    bool
	}{
		{"same origin", map[string]string{"Origin": "http://media-manager.test"}, true},
		{"same origin referer", map[string]string{"Referer": "http://media-manager.test/token/min-side"}, true},
		{"same-origin fetch site", map[string]string{"Sec-Fetch-Site": "same-origin"}, true},
		{"missing csrf headers", nil, false},
		{"wrong origin", map[string]string{"Origin": "https://evil.example"}, false},
		{"null origin", map[string]string{"Origin": "null"}, false},
		{"same-site fetch", map[string]string{"Sec-Fetch-Site": "same-site"}, false},
		{"cross-site fetch", map[string]string{"Sec-Fetch-Site": "cross-site"}, false},
		{"wrong referer host", map[string]string{"Referer": "https://evil.example/x"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := samePortalOrigin(request(tc.headers)); got != tc.want {
				t.Fatalf("samePortalOrigin=%v want %v", got, tc.want)
			}
		})
	}
}
