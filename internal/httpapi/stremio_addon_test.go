package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

type fakeStremioControl struct {
	sharedEnabled bool
	sharedCleared int
}

func (f *fakeStremioControl) Playback() ([]stremio.PlaybackSession, []stremio.PlaybackSession) {
	return nil, nil
}
func (f *fakeStremioControl) ClearSharedPlaybackHistory() int    { return f.sharedCleared }
func (f *fakeStremioControl) Viewers() []stremio.ViewerLink      { return nil }
func (f *fakeStremioControl) SharedLinksEnabled() bool           { return f.sharedEnabled }
func (f *fakeStremioControl) SetSharedLinksEnabled(v bool) error { f.sharedEnabled = v; return nil }
func (f *fakeStremioControl) RemoveViewer(string) error          { return nil }
func (f *fakeStremioControl) AddViewer(string, string) (stremio.ViewerLink, error) {
	return stremio.ViewerLink{}, nil
}
func (f *fakeStremioControl) RenameViewer(string, string) (stremio.ViewerLink, error) {
	return stremio.ViewerLink{}, nil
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

	rec = call(http.MethodDelete, "/api/v1/system/playback/shared-history", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":7`) {
		t.Fatalf("DELETE shared-history: status=%d body=%s", rec.Code, rec.Body.String())
	}
}
