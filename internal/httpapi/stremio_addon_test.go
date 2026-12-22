package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

type fakeStremioControl struct {
	sharedClearErr   error
	sharedClearBlock bool
	sharedEnabled    bool
	sharedCleared    int
	dolbyVision      string
	device           string
	language         string
	maxStreams       int
	terminatedID     string
	lintReport       stremio.CatalogLintReport
	preview          stremio.CatalogRowPreview
	previewFound     bool
	sharingAlerts    []stremio.ViewerSharingAlert
	retryInput       stremio.PremeasureRetryInput
	retryResult      stremio.PremeasureRetryResult
	retryErr         error
	tonightResult    stremio.PremeasureTonightResult
	tonightErr       error
	readiness        []stremio.StreamingReadiness
	readinessCalls   int
	persistQueues    []stremio.PersistQueueStats
	catalogsMissTMDB bool
	tmdbChanges      int
	viewers          []stremio.ViewerLink
	nothingPlayed    bool
	collections      []stremio.CollectionView
	tileFile         string
}

func (f *fakeStremioControl) Playback(liveOnly bool) ([]stremio.PlaybackSession, []stremio.PlaybackSession) {
	if f.nothingPlayed {
		return nil, nil
	}
	live := []stremio.PlaybackSession{{ID: "watching"}}
	if liveOnly {
		return live, nil
	}
	return live, []stremio.PlaybackSession{{ID: "finished", StartedAt: time.Now()}}
}
func (f *fakeStremioControl) Played() bool                                { return !f.nothingPlayed }
func (f *fakeStremioControl) SharingAlerts() []stremio.ViewerSharingAlert { return f.sharingAlerts }
func (f *fakeStremioControl) PlaybackShield() stremio.PlaybackShieldStatus {
	return stremio.PlaybackShieldStatus{Enabled: true, Active: true, LiveStreams: 1}
}
func (f *fakeStremioControl) PersistQueues() []stremio.PersistQueueStats {
	return f.persistQueues
}
func (f *fakeStremioControl) TerminatePlayback(sessionID string) (bool, int) {
	if sessionID != "watching" {
		return false, 0
	}
	f.terminatedID = sessionID
	return true, 2
}
func (f *fakeStremioControl) ClearSharedPlaybackHistory(ctx context.Context) (int, error) {
	if f.sharedClearBlock {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	return f.sharedCleared, f.sharedClearErr
}
func (f *fakeStremioControl) Viewers() []stremio.ViewerLink      { return f.viewers }
func (f *fakeStremioControl) SharedLinksEnabled() bool           { return f.sharedEnabled }
func (f *fakeStremioControl) SetSharedLinksEnabled(v bool) error { f.sharedEnabled = v; return nil }
func (f *fakeStremioControl) RemoveViewer(string) error          { return nil }
func (f *fakeStremioControl) Readiness() []stremio.StreamingReadiness {
	f.readinessCalls++
	return f.readiness
}

func (f *fakeStremioControl) RetryPremeasure(_ context.Context, input stremio.PremeasureRetryInput) (stremio.PremeasureRetryResult, error) {
	f.retryInput = input
	return f.retryResult, f.retryErr
}

func (f *fakeStremioControl) PremeasureTonight(context.Context) (stremio.PremeasureTonightResult, error) {
	return f.tonightResult, f.tonightErr
}

func (f *fakeStremioControl) LiveSettings() stremio.LiveSettings {
	return stremio.LiveSettings{Profiles: map[string]stremio.ProfileLiveSettings{}}
}

func (f *fakeStremioControl) ApplyLiveSettings(stremio.LiveSettings) error { return nil }

func (f *fakeStremioControl) ReleaseBans(context.Context) ([]stremio.ReleaseBan, error) {
	return nil, nil
}

func (f *fakeStremioControl) BanRelease(context.Context, string, string) (stremio.ReleaseBan, error) {
	return stremio.ReleaseBan{}, stremio.ErrBansUnavailable
}

func (f *fakeStremioControl) UnbanRelease(context.Context, string) error { return nil }

func (f *fakeStremioControl) ClearReleaseFailure(context.Context, string, string) error {
	return nil
}

func (f *fakeStremioControl) RotateViewer(string) (stremio.ViewerLink, error) {
	return stremio.ViewerLink{}, stremio.ErrViewerNotFound
}

func (f *fakeStremioControl) NuvioSync() stremio.NuvioSyncStatus { return stremio.NuvioSyncStatus{} }

func (f *fakeStremioControl) RequestNuvioSync(string) (stremio.NuvioSyncOrder, error) {
	return stremio.NuvioSyncOrder{}, stremio.ErrBridgeMissing
}

func (f *fakeStremioControl) Collections(context.Context, string) ([]stremio.CollectionView, error) {
	if f.collections == nil {
		return nil, stremio.ErrCatalogMissing
	}
	return f.collections, nil
}

func (f *fakeStremioControl) TileArt(_, _, kind string) (string, error) {
	if f.tileFile == "" || kind != "cover" {
		return "", stremio.ErrTileMissing
	}
	return f.tileFile, nil
}

func (f *fakeStremioControl) SetTileArt(context.Context, string, string, string, []byte) error {
	return stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) SetTileHero(context.Context, string, string, string) error {
	return stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) RemoveTileArt(context.Context, string, string, string) error {
	return stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) CatalogConfig(string) (stremio.CatalogConfig, error) {
	return stremio.CatalogConfig{}, stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) BuiltinCatalogConfig(string) ([]byte, error) {
	return nil, stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) CheckCatalogConfig(string, []byte) (stremio.CatalogLint, error) {
	return stremio.CatalogLint{}, stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) LintCatalogConfig(string, []byte) (stremio.CatalogLintReport, error) {
	return f.lintReport, nil
}

func (f *fakeStremioControl) PreviewCatalogRow(string, []byte, string) (stremio.CatalogRowPreview, bool, error) {
	return f.preview, f.previewFound, nil
}

func (f *fakeStremioControl) SaveCatalogConfig(string, []byte, func([]byte) error) (stremio.CatalogLint, error) {
	return stremio.CatalogLint{}, stremio.ErrCatalogMissing
}

func (f *fakeStremioControl) AddViewer(string, string, *time.Time) (stremio.ViewerLink, error) {
	return stremio.ViewerLink{}, nil
}
func (f *fakeStremioControl) UpdateViewerLanguage(name string, language *string) (stremio.ViewerLink, error) {
	if language != nil {
		f.language = name + "=" + *language
	}
	return stremio.ViewerLink{Name: name, Language: f.language}, nil
}

func (f *fakeStremioControl) UpdateViewer(name string, newName, dolbyVision, device *string, maxStreams *int, profile *string, expiresAt *time.Time) (stremio.ViewerLink, error) {
	if newName != nil {
		name = *newName
	}
	if dolbyVision != nil {
		f.dolbyVision = name + "=" + *dolbyVision
	}
	if device != nil {
		f.device = *device
	}
	if maxStreams != nil {
		f.maxStreams = *maxStreams
	}
	return stremio.ViewerLink{Name: name, Device: f.device, MaxConcurrentStreams: f.maxStreams}, nil
}

func TestStremioViewerDolbyVisionChoice(t *testing.T) {
	owner := strings.Repeat("o", 32)
	addonInfo := &StremioAddon{Enabled: true, Version: "test", ManifestURL: "https://stremio.example.test/t/manifest.json"}
	server, err := New(Config{OwnerToken: owner, Version: "test", StremioAddon: addonInfo}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{sharedEnabled: true}
	server.SetStremio(ctrl)
	call := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PATCH", "/api/v1/settings/stremio/viewers/Far", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		return w
	}
	if w := call(`{"dolby_vision":"yes"}`); w.Code != 200 || ctrl.dolbyVision != "Far=yes" {
		t.Fatalf("set yes: %d %s (%q)", w.Code, w.Body, ctrl.dolbyVision)
	}
	if w := call(`{"name":"Mads","dolby_vision":"no"}`); w.Code != 200 || ctrl.dolbyVision != "Mads=no" {
		t.Fatalf("rename and set together: %d %q", w.Code, ctrl.dolbyVision)
	}
	if w := call(`{"dolby_vision":"maybe"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_dolby_vision") {
		t.Fatalf("invalid choice accepted: %d", w.Code)
	}
	if w := call(`{"device":"hd"}`); w.Code != 200 || ctrl.device != "hd" || !strings.Contains(w.Body.String(), `"device":"hd"`) {
		t.Fatal(w.Code, w.Body)
	}
	if w := call(`{"device":"other","dolby_vision":"yes"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_device") || ctrl.device != "hd" || ctrl.dolbyVision != "Mads=no" {
		t.Fatal(w.Code, w.Body)
	}
	if w := call(`{"device":""}`); w.Code != 200 || ctrl.device != "" {
		t.Fatal(w.Code, w.Body)
	}
	if w := call(`{"language":"danish_audio"}`); w.Code != 200 || ctrl.language != "Far=danish_audio" || !strings.Contains(w.Body.String(), `"language"`) {
		t.Fatalf("set language: %d %s (%q)", w.Code, w.Body, ctrl.language)
	}
	if w := call(`{"language":"klingon"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_language") {
		t.Fatalf("invalid language accepted: %d %s", w.Code, w.Body)
	}
	if w := call(`{}`); w.Code != 400 {
		t.Fatalf("empty patch accepted: %d", w.Code)
	}
	if w := call(`{"max_concurrent_streams":2}`); w.Code != 200 || ctrl.maxStreams != 2 || !strings.Contains(w.Body.String(), `"max_concurrent_streams":2`) {
		t.Fatalf("set max_concurrent_streams: %d %s", w.Code, w.Body)
	}
	if w := call(`{"max_concurrent_streams":5}`); w.Code != 200 || ctrl.maxStreams != 5 {
		t.Fatalf("set max_concurrent_streams 5: %d %s", w.Code, w.Body)
	}
	if w := call(`{"max_concurrent_streams":6}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_max_concurrent_streams") {
		t.Fatalf("max_concurrent_streams 6 accepted: %d %s", w.Code, w.Body)
	}
	if w := call(`{"max_concurrent_streams":25}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_max_concurrent_streams") {
		t.Fatalf("invalid max_concurrent_streams accepted: %d %s", w.Code, w.Body)
	}
}

func TestStremioSharedSettingsAndHistoryCleanupRoutes(t *testing.T) {
	owner := strings.Repeat("o", 32)
	addonInfo := &StremioAddon{Enabled: true, Version: "test", ManifestURL: "https://stremio.example.test/t/manifest.json"}
	server, err := New(Config{OwnerToken: owner, Version: "test", StremioAddon: addonInfo}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{sharedEnabled: true, sharedCleared: 7}
	server.SetStremio(ctrl)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+owner)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		return rec
	}

	rec := call(http.MethodPatch, "/api/v1/settings/stremio", `{"shared_links_enabled":false}`)
	if rec.Code != http.StatusOK || ctrl.sharedEnabled {
		t.Fatalf("PATCH settings: status=%d enabled=%v body=%s", rec.Code, ctrl.sharedEnabled, rec.Body.String())
	}
	var settingsEnv struct {
		Data StremioAddon `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settingsEnv); err != nil || settingsEnv.Data.SharedLinksEnabled {
		t.Fatalf("PATCH response = %+v err=%v", settingsEnv, err)
	}

	ctrl.sharedClearErr = errors.New("database unavailable")
	rec = call(http.MethodDelete, "/api/v1/system/playback/shared-history", "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "history_not_cleared") {
		t.Fatalf("DELETE shared-history failure: status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.sharedClearErr = fmt.Errorf("snapshot pending: %w", stremio.ErrPlaybackHistoryWriteUnconfirmed)
	rec = call(http.MethodDelete, "/api/v1/system/playback/shared-history", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "history_clear_unconfirmed") {
		t.Fatalf("DELETE shared-history unconfirmed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.sharedClearErr = nil
	oldTimeout := sharedHistoryClearConfirmTimeout
	sharedHistoryClearConfirmTimeout = 20 * time.Millisecond
	t.Cleanup(func() { sharedHistoryClearConfirmTimeout = oldTimeout })
	ctrl.sharedClearErr = nil
	ctrl.sharedClearBlock = true
	rec = call(http.MethodDelete, "/api/v1/system/playback/shared-history", "")
	if rec.Code != http.StatusGatewayTimeout || !strings.Contains(rec.Body.String(), "history_clear_unconfirmed") {
		t.Fatalf("DELETE unconfirmed shared-history: status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.sharedClearBlock = false
	rec = call(http.MethodDelete, "/api/v1/system/playback/shared-history", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":7`) {
		t.Fatalf("DELETE shared-history: status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = call(http.MethodPost, "/api/v1/system/playback/terminate", `{"session_id":"watching"}`)
	if rec.Code != http.StatusOK || ctrl.terminatedID != "watching" || !strings.Contains(rec.Body.String(), `"cancelled_requests":2`) {
		t.Fatalf("POST terminate: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodPost, "/api/v1/system/playback/terminate", `{"session_id":"missing"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST terminate missing: status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodPost, "/api/v1/system/playback/terminate", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST terminate empty: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func (f *fakeStremioControl) CatalogProfiles(context.Context, bool) ([]stremio.CatalogProfile, error) {
	return []stremio.CatalogProfile{}, nil
}

func (f *fakeStremioControl) CatalogsMissTMDB(context.Context) bool { return f.catalogsMissTMDB }
func (f *fakeStremioControl) TMDBChanged()                          { f.tmdbChanges++ }

func (f *fakeStremioControl) StartCatalog(profile string, audit func() error) error {
	if profile == "main" {
		return audit()
	}
	return stremio.ErrCatalogBusy
}

func TestOwnerCatalogBuildIsAuditedBeforeAcceptance(t *testing.T) {
	store := openHTTPTestStore(t)
	owner := strings.Repeat("o", 32)
	server, err := New(Config{OwnerToken: owner, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(&fakeStremioControl{})
	for _, tc := range []struct {
		profile, token string
		want           int
	}{{"main", "", 401}, {"kids", owner, 409}, {"main", owner, 202}} {
		req := httptest.NewRequest("POST", "/api/v1/system/catalogs/"+tc.profile+"/refresh", nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("status %d, want %d", rec.Code, tc.want)
		}
	}
	var count int
	err = store.Pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE actor='owner' AND action='catalog.build_requested' AND detail->>'profile'='main'`).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("audit count %d: %v", count, err)
	}
}

func (f *fakeStremioControl) CatalogRow(profile, id string) (stremio.CatalogRowView, bool) {
	return stremio.CatalogRowView{ID: id, TitleCount: 1, Titles: []stremio.CatalogTitle{{Name: "Film"}}}, profile == "kids" && id == "films"
}

func TestPlaybackAndCatalogReadModes(t *testing.T) {
	owner := strings.Repeat("x", 32)
	s, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	s.SetStremio(&fakeStremioControl{sharingAlerts: []stremio.ViewerSharingAlert{{
		ViewerID: "11111111-1111-4111-8111-111111111111", Viewer: "Thor", Profile: "main", Addresses: []string{"198.51.100.7", "203.0.113.5"},
	}}})
	for _, tc := range []struct {
		path     string
		code     int
		fragment string
	}{
		{"playback?live_only=true", 200, `"history":[]`},
		{"playback?live_only=true", 200, `"id":"watching"`},
		{"playback?days=1", 200, `"id":"finished"`},
		{"playback?days=1", 200, `"sharing_alerts":[{"viewer_id":"11111111-1111-4111-8111-111111111111"`},
		{"catalogs/kids/rows/films", 200, `"name":"Film"`},
		{"catalogs/main/rows/films", 404, "catalog_missing"},
	} {
		req := httptest.NewRequest("GET", "/api/v1/system/"+tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		res := httptest.NewRecorder()
		s.Handler().ServeHTTP(res, req)
		if res.Code != tc.code || !strings.Contains(res.Body.String(), tc.fragment) {
			t.Fatalf("%s status=%d body=%s", tc.path, res.Code, res.Body.String())
		}
	}
}

func TestCatalogPreviewRouteReturnsRowPosters(t *testing.T) {
	owner := strings.Repeat("o", 32)
	addonInfo := &StremioAddon{Enabled: true, Version: "test", ManifestURL: "https://stremio.example.test/t/manifest.json"}
	server, err := New(Config{OwnerToken: owner, Version: "test", StremioAddon: addonInfo}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{
		previewFound: true,
		preview: stremio.CatalogRowPreview{
			ID: "a", Name: "Populære", TitleCount: 30,
			Titles: []stremio.CatalogTitle{{Name: "Testfilmen", Poster: "https://poster.example/1.jpg", Year: "2024"}},
		},
	}
	server.SetStremio(ctrl)
	req := httptest.NewRequest("POST", "/api/v1/system/catalogs/main/preview", strings.NewReader(`{"config":{"libraries":[]},"row_id":"a"}`))
	req.Header.Set("Authorization", "Bearer "+owner)
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body)
	}
	var body struct {
		Data stremio.CatalogRowPreview `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.ID != "a" || body.Data.TitleCount != 30 || len(body.Data.Titles) != 1 || body.Data.Titles[0].Poster != "https://poster.example/1.jpg" {
		t.Fatalf("preview = %+v", body.Data)
	}

	missing := httptest.NewRequest("POST", "/api/v1/system/catalogs/main/preview", strings.NewReader(`{"config":{"libraries":[]}}`))
	missing.Header.Set("Authorization", "Bearer "+owner)
	missing.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, missing)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_json") {
		t.Fatalf("missing row status=%d body=%s", response.Code, response.Body)
	}

	ctrl.previewFound = false
	unknown := httptest.NewRequest("POST", "/api/v1/system/catalogs/main/preview", strings.NewReader(`{"config":{"libraries":[]},"row_id":"nope"}`))
	unknown.Header.Set("Authorization", "Bearer "+owner)
	unknown.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, unknown)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "catalog_missing") {
		t.Fatalf("unknown row status=%d body=%s", response.Code, response.Body)
	}
}

func TestGuestPassEndIsBounded(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if end, ok := guestPassEnd(0, now); !ok || !end.IsZero() {
		t.Fatalf("0 hours = %v, %v", end, ok)
	}
	if end, ok := guestPassEnd(48, now); !ok || !end.Equal(now.Add(48*time.Hour)) {
		t.Fatalf("48 hours = %v, %v", end, ok)
	}
	for _, hours := range []int{-1, maxGuestPassHours + 1} {
		if _, ok := guestPassEnd(hours, now); ok {
			t.Fatalf("%d hours accepted", hours)
		}
	}
}

func TestCatalogLintRouteReturnsStructuredWarnings(t *testing.T) {
	owner := strings.Repeat("o", 32)
	addonInfo := &StremioAddon{Enabled: true, Version: "test", ManifestURL: "https://stremio.example.test/t/manifest.json"}
	server, err := New(Config{OwnerToken: owner, Version: "test", StremioAddon: addonInfo}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{lintReport: stremio.CatalogLintReport{
		Errors: []string{},
		Rows:   2,
		Warnings: []stremio.CatalogLintWarning{{
			Code:    "catalog_rows_overlap",
			Rows:    []stremio.CatalogLintRow{{ID: "a", Name: "Populære", Library: "Film"}, {ID: "b", Name: "Nye", Library: "Film"}},
			Percent: 75,
		}},
	}}
	server.SetStremio(ctrl)
	req := httptest.NewRequest("POST", "/api/v1/system/catalogs/main/lint", strings.NewReader(`{"config":{"libraries":[]}}`))
	req.Header.Set("Authorization", "Bearer "+owner)
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body)
	}
	var body struct {
		Data struct {
			Lint stremio.CatalogLintReport `json:"lint"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Lint.Rows != 2 || len(body.Data.Lint.Warnings) != 1 || body.Data.Lint.Warnings[0].Percent != 75 {
		t.Fatalf("lint = %+v", body.Data.Lint)
	}
	if rows := body.Data.Lint.Warnings[0].Rows; len(rows) != 2 || rows[0].Library != "Film" || rows[1].ID != "b" {
		t.Fatalf("rows = %+v", rows)
	}

	bad := httptest.NewRequest("POST", "/api/v1/system/catalogs/main/lint", strings.NewReader(`{}`))
	bad.Header.Set("Authorization", "Bearer "+owner)
	bad.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	server.Handler().ServeHTTP(response, bad)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_json") {
		t.Fatalf("missing config status=%d body=%s", response.Code, response.Body)
	}
}

func TestRetryPremeasureRouteIsOwnerOnlyAndMapsRefusals(t *testing.T) {
	owner := strings.Repeat("o", 32)
	server, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{retryResult: stremio.PremeasureRetryResult{IMDb: "tt1234567", Kind: "movie", Outcome: "covered", Reason: "Udgave klargjort"}}
	server.SetStremio(ctrl)
	call := func(token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/system/streaming/premeasure", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := call("", `{"profile":"main","imdb":"tt1234567"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous retry status=%d", rec.Code)
	}
	if rec := call(owner, `{"profile":"main","imdb":"tt1234567","kind":"movie"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"outcome":"covered"`) || ctrl.retryInput.IMDb != "tt1234567" {
		t.Fatalf("retry status=%d body=%s input=%+v", rec.Code, rec.Body.String(), ctrl.retryInput)
	}
	ctrl.retryErr = stremio.ErrPremeasureBusy
	if rec := call(owner, `{"profile":"main","imdb":"tt1234567"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "premeasure_busy") {
		t.Fatalf("busy retry status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.retryErr = stremio.ErrPremeasureTarget
	if rec := call(owner, `{"profile":"main","imdb":"bad"}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_request") {
		t.Fatalf("invalid retry status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.retryErr = stremio.ErrPremeasureProfile
	if rec := call(owner, `{"profile":"nope","imdb":"tt1234567"}`); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "not_found") {
		t.Fatalf("unknown profile retry status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := call(owner, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty body status=%d", rec.Code)
	}
}

func TestPremeasureTonightRouteIsOwnerOnlyAndMapsRefusals(t *testing.T) {
	owner := strings.Repeat("o", 32)
	server, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeStremioControl{tonightResult: stremio.PremeasureTonightResult{Status: stremio.PremeasureTonightQueued, Queued: 2}}
	server.SetStremio(ctrl)
	call := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/v1/system/streaming/premeasure/tonight", nil)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := call(""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous tonight status=%d", rec.Code)
	}
	if rec := call(owner); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"queued"`) || !strings.Contains(rec.Body.String(), `"queued":2`) {
		t.Fatalf("tonight status=%d body=%s", rec.Code, rec.Body.String())
	}
	ctrl.tonightErr = stremio.ErrPremeasureBusy
	if rec := call(owner); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "premeasure_busy") {
		t.Fatalf("busy tonight status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// TestOwnTilePicturesLoadFromTheWebsitesAddress: the page may only load
// pictures from its own address, not from the addon's.
func TestOwnTilePicturesLoadFromTheWebsitesAddress(t *testing.T) {
	owner := strings.Repeat("x", 32)
	s, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "mm-film.jpg")
	if err := os.WriteFile(file, []byte("\xff\xd8\xffbillede"), 0o600); err != nil {
		t.Fatal(err)
	}
	saved := time.UnixMilli(1_700_000_000_123)
	s.SetStremio(&fakeStremioControl{tileFile: file, collections: []stremio.CollectionView{{ID: "c", Folders: []stremio.CollectionTile{
		{ID: "mm-film", Cover: "https://addon.example/art/mm-film.jpg", OwnCover: true, CoverAt: saved, Logo: "https://image.tmdb.org/logo.png"},
		{ID: "mm-serier", Cover: "https://image.tmdb.org/cover.jpg"},
	}}}})
	call := func(path, token string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+token)
		recorder := httptest.NewRecorder()
		s.Handler().ServeHTTP(recorder, request)
		return recorder
	}
	const cover = "/api/v1/system/nuvio-collections/main/tiles/mm-film/cover"
	body := call("/api/v1/system/nuvio-collections/main", owner).Body.String()
	for _, want := range []string{`"cover":"` + cover + `?v=1700000000123"`, `"logo":"https://image.tmdb.org/logo.png"`, `"cover":"https://image.tmdb.org/cover.jpg"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("collections lack %s: %s", want, body)
		}
	}
	if got := call(cover+"?v=1700000000123", owner); got.Code != http.StatusOK || got.Header().Get("Content-Type") != "image/jpeg" || !strings.HasSuffix(got.Body.String(), "billede") {
		t.Fatalf("picture: status=%d type=%q", got.Code, got.Header().Get("Content-Type"))
	}
	if got := call(strings.Replace(cover, "/cover", "/logo", 1), owner); got.Code != http.StatusNotFound {
		t.Fatalf("a logo that was never made: status=%d", got.Code)
	}
	if got := call(cover, ""); got.Code != http.StatusUnauthorized {
		t.Fatalf("without the owner's token: status=%d", got.Code)
	}
}

// TestReadsAnswerEmptyWhileTheAddonIsOff: Status, Kataloger and Fejlrapporter
// also show an installation without Nuvio and Stremio.
func TestReadsAnswerEmptyWhileTheAddonIsOff(t *testing.T) {
	owner := strings.Repeat("x", 32)
	s, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/api/v1/system/catalogs?summary=true": `{"data":[]}`,
		"/api/v1/system/nuvio-profiles":        `{"data":{"available":false}}`,
		"/api/v1/streaming/release-bans":       `{"data":[]}`,
		"/api/v1/system/streaming":             `{"data":[]}`,
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+owner)
		recorder := httptest.NewRecorder()
		s.Handler().ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != want {
			t.Fatalf("%s: status=%d body=%s", path, recorder.Code, recorder.Body)
		}
	}
}
