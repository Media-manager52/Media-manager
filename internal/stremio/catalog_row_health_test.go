package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func rowGet(t *testing.T, a *addon, url string) (int, http.Header, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, rec.Header(), body
}

func manifestIDs(t *testing.T, body []byte) []string {
	t.Helper()
	var m struct {
		Catalogs []struct {
			ID string `json:"id"`
		} `json:"catalogs"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, c := range m.Catalogs {
		ids = append(ids, c.ID)
	}
	return ids
}

func TestManifestSurvivesFailingRowAndAllRowsFailing(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	url := "/" + testToken + "/manifest.json"
	_, _, healthy := rowGet(t, a, url)
	want := manifestIDs(t, healthy)
	logs := captureLogs(t)

	a.rowHook = func(name string) {
		if name == "library" {
			panic("boom " + testToken + " apikey=secret-0123456789abcdef")
		}
	}
	code, h, body := rowGet(t, a, url)
	if code != 200 {
		t.Fatalf("status %d", code)
	}
	got := manifestIDs(t, body)
	if len(got) >= len(want) && len(want) > 0 {
		t.Fatalf("failed row not omitted: %v vs %v", got, want)
	}
	if strings.Contains(h.Get("Cache-Control"), "max-age=") && !strings.Contains(h.Get("Cache-Control"), "max-age=30") {
		t.Fatalf("cache %q", h.Get("Cache-Control"))
	}
	out := logs.String()
	if strings.Count(out, "manifest:library") != 1 {
		t.Fatalf("want one log line: %s", out)
	}
	if strings.Contains(out, testToken) || strings.Contains(out, "secret-0123456789abcdef") {
		t.Fatalf("log not redacted: %s", out)
	}
	if !a.rowHealth.failing("manifest:library") {
		t.Fatal("row not flagged failing")
	}

	a.rowHook = func(string) { panic("all") }
	code, _, body = rowGet(t, a, url)
	var m map[string]any
	if code != 200 || json.Unmarshal(body, &m) != nil {
		t.Fatalf("status %d body %s", code, body)
	}
	if c, ok := m["catalogs"].([]any); !ok || len(c) != 0 {
		t.Fatalf("catalogs %v", m["catalogs"])
	}

	a.rowHook = nil
	_, _, again := rowGet(t, a, url)
	if string(again) != string(healthy) {
		t.Fatal("healthy manifest changed")
	}
	if a.rowHealth.failing("manifest:library") {
		t.Fatal("row still failing after recovery")
	}
}

func TestCatalogPanicGivesEmptyShortCachedAnswer(t *testing.T) {
	mm, root := fixture(t)
	_, a := newTestAddon(t, mm, root)
	url := "/" + testToken + "/catalog/movie/mm-movies.json"
	a.rowHook = func(name string) {
		if name == "catalog:mm-movies" {
			panic("boom")
		}
	}
	code, h, body := rowGet(t, a, url)
	if code != 200 || strings.TrimSpace(string(body)) != `{"metas":[]}` {
		t.Fatalf("%d %s", code, body)
	}
	if !strings.Contains(h.Get("Cache-Control"), "max-age=30") || h.Get(degradedHeader) != "" {
		t.Fatalf("headers %v", h)
	}
}

func TestCancelledRequestDoesNotMarkRowFailed(t *testing.T) {
	a := &addon{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if a.rowFailed(ctx, "manifest", "x", "boom") || a.rowHealth.failing("x") {
		t.Fatal("cancelled request poisoned health")
	}
}

type failingWatchlist struct{ err error }

func (f failingWatchlist) Add(context.Context, string, WatchItem) error { return f.err }
func (f failingWatchlist) Remove(context.Context, string, string) error { return f.err }
func (f failingWatchlist) List(context.Context, string) ([]WatchItem, error) {
	return nil, f.err
}
func (f failingWatchlist) ProfileTitles(context.Context, string, int) ([]WatchItem, error) {
	return nil, f.err
}

func newSnapshotRowAddon(t *testing.T) *addon {
	t.Helper()
	set := snapshotCatalogSet(t, `{"libraries":[{"id":"film","name":"Film","type":"movie","rows":[
		{"id":"film-a","name":"A"},
		{"id":"film-b","name":"B"}]}]}`)
	a := &addon{cfg: config{AddonToken: testToken}}
	a.catalogSet.Store(set)
	a.snapshot.Store(&catalogSnapshot{
		GeneratedAt: "now",
		Catalogs: map[string][]catalogSnapshotItem{
			"film-a": {{ID: "tt0000001", Type: "movie", Name: "One"}},
			"film-b": {{ID: "tt0000002", Type: "movie", Name: "Two"}},
		},
	})
	return a
}

func TestManifestOmitsWatchlistErrorAndKeepsOtherRows(t *testing.T) {
	a := newSnapshotRowAddon(t)
	healthyList := &memoryWatchlist{items: map[string][]WatchItem{"v1": {{IMDb: "tt0000001", Kind: "movie", Title: "One"}}}}
	a.watchlist = healthyList
	req := func(ctx context.Context) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/"+testToken+"/manifest.json", nil)
		return r.WithContext(withViewer(ctx, requestViewer{ID: "v1", Profile: "main"}))
	}
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req(t.Context()))
	healthyBody := append([]byte(nil), rec.Body.Bytes()...)
	healthyIDs := manifestIDs(t, healthyBody)
	if len(healthyIDs) == 0 {
		t.Fatalf("healthy manifest = %s", healthyBody)
	}

	secret := "boom apikey=secret-0123456789abcdefabcdef"
	a.watchlist = failingWatchlist{err: errors.New(secret)}
	logs := captureLogs(t)
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req(t.Context()))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	gotIDs := manifestIDs(t, rec.Body.Bytes())
	if len(gotIDs) >= len(healthyIDs) {
		t.Fatalf("failing watchlist row not omitted: got %v want fewer than %v", gotIDs, healthyIDs)
	}
	for _, id := range gotIDs {
		if id == watchlistCatalogID {
			t.Fatalf("failing watchlist row still listed: %v", gotIDs)
		}
	}
	out := logs.String()
	if strings.Count(out, "watchlist/mm-min-liste") != 1 {
		t.Fatalf("want one failure line naming the row: %s", out)
	}
	if strings.Contains(out, "secret-0123456789abcdefabcdef") {
		t.Fatalf("log not redacted: %s", out)
	}
	if a.rowHealth.failures("manifest:watchlist/mm-min-liste") != 1 {
		t.Fatalf("failure count = %d", a.rowHealth.failures("manifest:watchlist/mm-min-liste"))
	}

	a.watchlist = healthyList
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req(t.Context()))
	if string(rec.Body.Bytes()) != string(healthyBody) {
		t.Fatal("healthy manifest changed after a partial failure")
	}
}

func TestSnapshotSearchKeepsHealthyRowsWhenOneRowFails(t *testing.T) {
	a := newSnapshotRowAddon(t)
	url := "/" + testToken + "/catalog/movie/film-search/search=o.json"
	logs := captureLogs(t)
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthy status %d", rec.Code)
	}
	healthy := append([]byte(nil), rec.Body.Bytes()...)
	var healthyBody struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(healthy, &healthyBody); err != nil || len(healthyBody.Metas) != 2 {
		t.Fatalf("healthy answer = %s (%v)", healthy, err)
	}

	a.rowHook = func(name string) {
		if name == "snapshot:film-b" {
			panic("secret=" + testToken)
		}
	}
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("partial status %d body %s", rec.Code, rec.Body.String())
	}
	var partial struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &partial); err != nil {
		t.Fatalf("partial answer not JSON: %v (%s)", err, rec.Body.String())
	}
	if len(partial.Metas) != 1 || partial.Metas[0]["id"] != "tt0000001" {
		t.Fatalf("partial answer = %v", partial.Metas)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age=30") {
		t.Fatalf("cache = %q", rec.Header().Get("Cache-Control"))
	}
	out := logs.String()
	if strings.Count(out, "catalog row film-b failed") != 1 {
		t.Fatalf("want one log per failed row: %s", out)
	}
	if strings.Contains(out, testToken) {
		t.Fatalf("log not redacted: %s", out)
	}
	if a.rowHealth.failures("film-b") != 1 {
		t.Fatalf("failure count = %d", a.rowHealth.failures("film-b"))
	}

	a.rowHook = func(string) { panic("all rows") }
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("all failed status %d body %s", rec.Code, rec.Body.String())
	}
	var empty struct {
		Metas []map[string]any `json:"metas"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &empty); err != nil || empty.Metas == nil || len(empty.Metas) != 0 {
		t.Fatalf("all-failed answer = %s (%v)", rec.Body.String(), err)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age=30") {
		t.Fatalf("all-failed cache = %q", rec.Header().Get("Cache-Control"))
	}

	a.rowHook = nil
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	if string(rec.Body.Bytes()) != string(healthy) {
		t.Fatalf("healthy answer changed:\nwant %s\ngot  %s", healthy, rec.Body.String())
	}
}

func TestFailingCatalogRowShowsInOwnerViewAndClears(t *testing.T) {
	a := newSnapshotRowAddon(t)
	set := a.cat()
	a.catalogSet.Store(&catalogSet{defs: append(append([]catalogDefinition{}, set.defs...), catalogDefinition{ID: "curated", Type: "movie", ShortName: "Curated"}), byID: set.byID})
	a.rowHook = func(name string) {
		if name == "catalog:film-a" {
			panic("missing profile")
		}
	}
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/film-a.json", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"metas":[]}` {
		t.Fatalf("failed catalog = %d %s", rec.Code, rec.Body.String())
	}
	profiles, err := (&Server{profiles: []*addon{a}}).CatalogProfiles(t.Context(), true)
	if err != nil || len(profiles) != 1 {
		t.Fatalf("profiles=%v err=%v", profiles, err)
	}
	found := false
	for _, row := range profiles[0].Rows {
		if row.ID == "film-a" {
			found = true
			if !row.Failing {
				t.Fatalf("row not shown as failing: %+v", row)
			}
		}
	}
	if !found {
		t.Fatal("failed row missing from owner view")
	}

	a.rowHook = nil
	rec = httptest.NewRecorder()
	a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/film-a.json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "tt0000001") {
		t.Fatalf("recovered catalog = %d %s", rec.Code, rec.Body.String())
	}
	profiles, err = (&Server{profiles: []*addon{a}}).CatalogProfiles(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range profiles[0].Rows {
		if row.ID == "film-a" && row.Failing {
			t.Fatalf("row still shown as failing: %+v", row)
		}
	}
}

func TestCancelledCatalogRequestDoesNotPoisonHealthOrCache(t *testing.T) {
	a := newSnapshotRowAddon(t)
	a.rowHook = func(string) { panic("boom") }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/"+testToken+"/catalog/movie/film-a.json", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if a.rowHealth.failing("film-a") || a.rowHealth.failures("film-a") != 0 {
		t.Fatal("cancelled request poisoned row health")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cancelled response cache = %q", got)
	}
	if got := rec.Header().Get(noStoreHeader); got != "" {
		t.Fatalf("internal no-store header leaked: %q", got)
	}
}

func TestManifestContractPerProfileAfterPartialFailure(t *testing.T) {
	main := newSnapshotRowAddon(t)
	main.cfg.PublicBaseURL = "https://owner.example.test"
	kids := newSnapshotRowAddon(t)
	kids.cfg = config{AddonToken: kidsTestToken, KidsMode: true, PublicBaseURL: "https://kids.example.test"}
	main.rowHook = func(name string) {
		if name == "manifest-row:film-b" {
			panic("broken row")
		}
	}
	read := func(a *addon, token string) map[string]any {
		rec := httptest.NewRecorder()
		a.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+token+"/manifest.json", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
		}
		var manifest map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
			t.Fatal(err)
		}
		validateManifestContract(t, manifest)
		return manifest
	}
	mainIDs := contractCatalogIDs(t, read(main, testToken))
	if !mainIDs["film-a"] || mainIDs["film-b"] {
		t.Fatalf("main catalog ids after partial failure = %v", mainIDs)
	}
	kidsIDs := contractCatalogIDs(t, read(kids, kidsTestToken))
	if !kidsIDs["film-a"] || !kidsIDs["film-b"] {
		t.Fatalf("kids catalog ids changed = %v", kidsIDs)
	}
}

func TestNoStoreWinsOverDegradedCacheHeader(t *testing.T) {
	cases := []struct {
		name string
		wrap func(http.HandlerFunc) http.HandlerFunc
	}{
		{"cacheResponse", func(next http.HandlerFunc) http.HandlerFunc {
			return cacheResponse(next, responseCacheCatalog)
		}},
		{"catalog", func(next http.HandlerFunc) http.HandlerFunc {
			return next
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := tc.wrap(func(w http.ResponseWriter, r *http.Request) {
				tmp, ok := w.(*bufferedResponse)
				if !ok {
					tmp = &bufferedResponse{header: w.Header()}
				}
				tmp.Header().Set(noStoreHeader, "1")
				tmp.Header().Set(degradedHeader, "1")
				writeJSON(tmp, http.StatusOK, rowFailureMaxAge, map[string]any{"metas": []any{}})
				if tmp != w {
					copyHeader(w.Header(), tmp.header)
					finishCatalogHeaders(w.Header())
					w.WriteHeader(tmp.status)
					_, _ = w.Write(tmp.body.Bytes())
				}
			})
			rec := httptest.NewRecorder()
			handler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
			if rec.Header().Get(noStoreHeader) != "" || rec.Header().Get(degradedHeader) != "" {
				t.Fatalf("internal markers leaked: %v", rec.Header())
			}
		})
	}
}

func TestRowHealthClearsAfterHealthyManifestAndSnapshotRows(t *testing.T) {
	a := newSnapshotRowAddon(t)
	manifestURL := "/" + testToken + "/manifest.json"
	searchURL := "/" + testToken + "/catalog/movie/film-search/search=o.json"

	a.rowHook = func(name string) {
		if name == "manifest-row:film-b" {
			panic("broken manifest row")
		}
	}
	rowGet(t, a, manifestURL)
	if !a.rowHealth.failing("film-b") || !a.rowHealth.failing("manifest:film-b") {
		t.Fatalf("manifest row failure not recorded: %+v", a.rowHealth.failed)
	}
	a.rowHook = nil
	rowGet(t, a, manifestURL)
	if a.rowHealth.failing("film-b") || a.rowHealth.failing("manifest:film-b") {
		t.Fatal("manifest row health not cleared after recovery")
	}

	a.rowHook = func(name string) {
		if name == "snapshot:film-b" {
			panic("broken snapshot row")
		}
	}
	rowGet(t, a, searchURL)
	if !a.rowHealth.failing("film-b") {
		t.Fatal("snapshot row failure not recorded")
	}
	a.rowHook = nil
	rowGet(t, a, searchURL)
	if a.rowHealth.failing("film-b") {
		t.Fatal("snapshot row health not cleared after recovery")
	}
}

func TestManifestPartialFailureKeepsRemainingRowOrder(t *testing.T) {
	a := newSnapshotRowAddon(t)
	url := "/" + testToken + "/manifest.json"
	code, _, healthy := rowGet(t, a, url)
	if code != http.StatusOK {
		t.Fatalf("healthy status %d", code)
	}
	want := manifestIDs(t, healthy)
	a.rowHook = func(name string) {
		if name == "manifest-row:film-b" {
			panic("broken row")
		}
	}
	code, h, body := rowGet(t, a, url)
	if code != http.StatusOK {
		t.Fatalf("partial status %d body %s", code, body)
	}
	got := manifestIDs(t, body)
	expected := []string{}
	for _, id := range want {
		if id != "film-b" {
			expected = append(expected, id)
		}
	}
	if len(expected) == len(want) {
		t.Fatalf("healthy manifest lacks film-b: %v", want)
	}
	if strings.Join(got, ",") != strings.Join(expected, ",") {
		t.Fatalf("row order changed: got %v want %v", got, expected)
	}
	if !strings.Contains(h.Get("Cache-Control"), "max-age=30") {
		t.Fatalf("partial cache = %q", h.Get("Cache-Control"))
	}
}

func TestCancelledManifestRequestDoesNotPoisonHealthOrCache(t *testing.T) {
	a := newSnapshotRowAddon(t)
	a.rowHook = func(name string) {
		if name == "manifest-row:film-a" {
			panic("broken row")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/"+testToken+"/manifest.json", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	a.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var manifest map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &manifest); err != nil {
		t.Fatalf("cancelled manifest is not JSON: %v", err)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cancelled manifest cache = %q", got)
	}
	if rec.Header().Get(noStoreHeader) != "" || rec.Header().Get(degradedHeader) != "" {
		t.Fatalf("internal markers leaked: %v", rec.Header())
	}
	if a.rowHealth.failing("film-a") || a.rowHealth.failing("manifest:film-a") {
		t.Fatal("cancelled manifest poisoned row health")
	}
}
