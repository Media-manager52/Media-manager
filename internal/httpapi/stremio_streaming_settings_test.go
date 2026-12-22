package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

// streamingSettingsControl reuses fakeStremioControl and keeps the live
// streaming settings in memory, validating them like the running addon.
type streamingSettingsControl struct {
	*fakeStremioControl
	mu      sync.Mutex
	live    stremio.LiveSettings
	applies int
}

var streamingSettingsClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func newStreamingSettingsControl(live stremio.LiveSettings) *streamingSettingsControl {
	return &streamingSettingsControl{fakeStremioControl: &fakeStremioControl{}, live: cloneLiveSettings(live)}
}

func cloneLiveSettings(live stremio.LiveSettings) stremio.LiveSettings {
	out := stremio.LiveSettings{PlaybackShield: live.PlaybackShield, Profiles: map[string]stremio.ProfileLiveSettings{}}
	for id, profile := range live.Profiles {
		out.Profiles[id] = profile
	}
	return out
}

func (c *streamingSettingsControl) LiveSettings() stremio.LiveSettings {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneLiveSettings(c.live)
}

func (c *streamingSettingsControl) ApplyLiveSettings(settings stremio.LiveSettings) error {
	for id, profile := range settings.Profiles {
		if id != "main" && id != "kids" {
			return stremio.ErrLiveSettingsInvalid
		}
		if profile.PremeasureAt != "" && !streamingSettingsClock.MatchString(profile.PremeasureAt) {
			return stremio.ErrLiveSettingsInvalid
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.live = cloneLiveSettings(settings)
	c.applies++
	return nil
}

func defaultStreamingSettings() stremio.LiveSettings {
	return stremio.LiveSettings{
		PlaybackShield: true,
		Profiles: map[string]stremio.ProfileLiveSettings{
			"main": {MeasureOnOpen: true, PremeasureAt: "03:45"},
			"kids": {MeasureOnOpen: false, PremeasureAt: "05:30"},
		},
	}
}

func streamingSettingsServer(t *testing.T, control *streamingSettingsControl, store *postgres.Store) *Server {
	t.Helper()
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(control)
	return server
}

func streamingSettingsCall(server *Server, method, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/api/v1/settings/streaming", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testOwnerToken)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

// TestStreamingSettingsRejectsInvalidAndEmptyInputWithDefaultsIntact proves
// a bad or empty request is a 400 client error (never a 500), answers with
// the error code whose Danish text is in web/src/i18n.ts, and leaves the
// .env defaults in effect.
func TestStreamingSettingsRejectsInvalidAndEmptyInputWithDefaultsIntact(t *testing.T) {
	control := newStreamingSettingsControl(defaultStreamingSettings())
	server := streamingSettingsServer(t, control, &postgres.Store{})

	for _, body := range []string{
		`{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"25:00"}}}`,
		`{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"  "}}}`,
	} {
		response := streamingSettingsCall(server, http.MethodPut, body)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_settings"`) {
			t.Fatalf("body %s: status=%d response=%s", body, response.Code, response.Body)
		}
	}
	for _, body := range []string{"", "{", `{"playback_shield":`} {
		response := streamingSettingsCall(server, http.MethodPut, body)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_json"`) {
			t.Fatalf("empty/broken body %q: status=%d response=%s", body, response.Code, response.Body)
		}
	}
	if got := control.LiveSettings(); got.Profiles["main"].PremeasureAt != "03:45" || !got.PlaybackShield {
		t.Fatalf("settings after rejected input = %+v, want .env defaults", got)
	}
	if control.applies != 0 {
		t.Fatalf("rejected input was applied %d times", control.applies)
	}
}

// TestStreamingSettingsPersistInRuntimeSettings proves the website's saved
// night time is kept in runtime_settings, applied on the next start, and an
// invalid save leaves both the stored value and .env defaults untouched.
func TestStreamingSettingsPersistInRuntimeSettings(t *testing.T) {
	store := openHTTPTestStore(t)
	ctx := context.Background()
	control := newStreamingSettingsControl(defaultStreamingSettings())
	server := streamingSettingsServer(t, control, store)

	get := streamingSettingsCall(server, http.MethodGet, "")
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"saved":false`) ||
		!strings.Contains(get.Body.String(), `"playback_shield":true`) ||
		!strings.Contains(get.Body.String(), `"premeasure_at":"03:45"`) ||
		!strings.Contains(get.Body.String(), `"premeasure_at":"05:30"`) {
		t.Fatalf("initial GET status=%d body=%s", get.Code, get.Body)
	}

	// Invalid input before any save falls back to the .env default and is not stored.
	bad := streamingSettingsCall(server, http.MethodPut, `{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"24:00"}}}`)
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), `"code":"invalid_settings"`) {
		t.Fatalf("invalid PUT status=%d body=%s", bad.Code, bad.Body)
	}
	get = streamingSettingsCall(server, http.MethodGet, "")
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"saved":false`) || !strings.Contains(get.Body.String(), `"premeasure_at":"03:45"`) {
		t.Fatalf("GET after invalid PUT status=%d body=%s", get.Code, get.Body)
	}
	var saved stremio.LiveSettings
	if found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved); err != nil || found {
		t.Fatalf("invalid PUT stored a setting: found=%v err=%v saved=%+v", found, err, saved)
	}

	body := `{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"11:00"},"kids":{"measure_on_open":true,"premeasure_at":"06:15"}}}`
	for i := 0; i < 2; i++ {
		response := streamingSettingsCall(server, http.MethodPut, body)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"saved":true`) || !strings.Contains(response.Body.String(), `"premeasure_at":"11:00"`) {
			t.Fatalf("PUT #%d status=%d body=%s", i+1, response.Code, response.Body)
		}
	}
	saved = stremio.LiveSettings{}
	if found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved); err != nil || !found ||
		saved.Profiles["main"] != (stremio.ProfileLiveSettings{MeasureOnOpen: true, PremeasureAt: "11:00"}) ||
		saved.Profiles["kids"] != (stremio.ProfileLiveSettings{MeasureOnOpen: true, PremeasureAt: "06:15"}) || !saved.PlaybackShield {
		t.Fatalf("stored setting found=%v err=%v saved=%+v", found, err, saved)
	}

	// A restart starts from the .env default, applies the stored values and
	// serves them from a fresh handler on the same store.
	restarted := newStreamingSettingsControl(defaultStreamingSettings())
	restartServer := streamingSettingsServer(t, restarted, store)
	if err := restartServer.ApplySavedStreamingSettings(ctx); err != nil {
		t.Fatal(err)
	}
	restartGet := streamingSettingsCall(restartServer, http.MethodGet, "")
	if restartGet.Code != http.StatusOK || !strings.Contains(restartGet.Body.String(), `"saved":true`) ||
		!strings.Contains(restartGet.Body.String(), `"playback_shield":true`) ||
		!strings.Contains(restartGet.Body.String(), `"premeasure_at":"11:00"`) ||
		!strings.Contains(restartGet.Body.String(), `"measure_on_open":true`) ||
		!strings.Contains(restartGet.Body.String(), `"premeasure_at":"06:15"`) {
		t.Fatalf("restarted GET status=%d body=%s", restartGet.Code, restartGet.Body)
	}

	// Later invalid times and unknown profiles do not overwrite the stored or
	// live settings; the API answers with the code whose Danish text is in i18n.
	for _, lateBadBody := range []string{
		`{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"5:30"}}}`,
		`{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"24:00"}}}`,
		`{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"12:60"}}}`,
		`{"playback_shield":true,"profiles":{"adult":{"measure_on_open":true,"premeasure_at":"11:00"}}}`,
	} {
		lateBad := streamingSettingsCall(server, http.MethodPut, lateBadBody)
		if lateBad.Code != http.StatusBadRequest || !strings.Contains(lateBad.Body.String(), `"code":"invalid_settings"`) {
			t.Fatalf("late invalid PUT %s status=%d body=%s", lateBadBody, lateBad.Code, lateBad.Body)
		}
	}
	if got := control.LiveSettings(); got.Profiles["main"].PremeasureAt != "11:00" || got.Profiles["kids"].PremeasureAt != "06:15" {
		t.Fatalf("live settings after invalid PUT = %+v, want the saved 11:00 and 06:15", got)
	}
	saved = stremio.LiveSettings{}
	if found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved); err != nil || !found || saved.Profiles["main"].PremeasureAt != "11:00" || saved.Profiles["kids"].PremeasureAt != "06:15" {
		t.Fatalf("stored setting after invalid PUT found=%v err=%v saved=%+v", found, err, saved)
	}
}

// TestTurningPlaybackShieldOffIsPersistedAndLeavesLivePlaybackUntouched proves
// the saved off state works on the next start and that changing it never
// terminates an active playback session or stream.
func TestTurningPlaybackShieldOffIsPersistedAndLeavesLivePlaybackUntouched(t *testing.T) {
	store := openHTTPTestStore(t)
	ctx := context.Background()
	control := newStreamingSettingsControl(defaultStreamingSettings())
	server := streamingSettingsServer(t, control, store)

	live, _ := control.Playback(true)
	if len(live) != 1 || live[0].ID != "watching" {
		t.Fatalf("initial live playback = %+v", live)
	}
	response := streamingSettingsCall(server, http.MethodPut,
		`{"playback_shield":false,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"03:45"},"kids":{"measure_on_open":false,"premeasure_at":"05:30"}}}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"saved":true`) || !strings.Contains(response.Body.String(), `"playback_shield":false`) {
		t.Fatalf("shield-off PUT status=%d body=%s", response.Code, response.Body)
	}
	if control.LiveSettings().PlaybackShield {
		t.Fatal("playback shield stayed on after saving it off")
	}
	if control.terminatedID != "" || control.applies != 1 {
		t.Fatalf("saving shield off terminated=%q applies=%d, want no termination and one apply", control.terminatedID, control.applies)
	}
	live, _ = control.Playback(true)
	if len(live) != 1 || live[0].ID != "watching" {
		t.Fatalf("live playback after shield off = %+v", live)
	}
	var saved stremio.LiveSettings
	if found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved); err != nil || !found || saved.PlaybackShield {
		t.Fatalf("stored shield-off setting found=%v err=%v saved=%+v", found, err, saved)
	}

	restarted := newStreamingSettingsControl(defaultStreamingSettings())
	restartServer := streamingSettingsServer(t, restarted, store)
	if err := restartServer.ApplySavedStreamingSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if restarted.LiveSettings().PlaybackShield {
		t.Fatal("restart did not apply the saved playback shield off")
	}
	restartGet := streamingSettingsCall(restartServer, http.MethodGet, "")
	if restartGet.Code != http.StatusOK || !strings.Contains(restartGet.Body.String(), `"saved":true`) || !strings.Contains(restartGet.Body.String(), `"playback_shield":false`) {
		t.Fatalf("restarted GET status=%d body=%s", restartGet.Code, restartGet.Body)
	}
}

// TestSavedStreamingSettingsSurviveASwitchedOffProfile proves that switching
// the children's profile off neither resets the adults' saved settings at the
// next start nor forgets the children's own.
func TestSavedStreamingSettingsSurviveASwitchedOffProfile(t *testing.T) {
	store := openHTTPTestStore(t)
	ctx := context.Background()
	both := defaultStreamingSettings()
	if put := streamingSettingsCall(streamingSettingsServer(t, newStreamingSettingsControl(both), store), http.MethodPut,
		`{"playback_shield":false,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"11:00"},"kids":{"measure_on_open":true,"premeasure_at":"06:15"}}}`); put.Code != http.StatusOK {
		t.Fatal(put.Body)
	}
	alone := defaultStreamingSettings()
	delete(alone.Profiles, "kids")
	control := &adultsOnlyControl{newStreamingSettingsControl(alone)}
	server := streamingSettingsServer(t, control.streamingSettingsControl, store)
	server.stremio = control
	if err := server.ApplySavedStreamingSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if got := control.LiveSettings(); got.PlaybackShield || got.Profiles["main"].PremeasureAt != "11:00" || len(got.Profiles) != 1 {
		t.Fatalf("the adults' saved settings were not applied: %+v", got)
	}
	if put := streamingSettingsCall(server, http.MethodPut, `{"playback_shield":true,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"12:00"}}}`); put.Code != http.StatusOK || strings.Contains(put.Body.String(), "kids") {
		t.Fatalf("%d %s", put.Code, put.Body)
	}
	restarted := newStreamingSettingsControl(both)
	if err := streamingSettingsServer(t, restarted, store).ApplySavedStreamingSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if got := restarted.LiveSettings(); got.Profiles["main"].PremeasureAt != "12:00" || got.Profiles["kids"].PremeasureAt != "06:15" {
		t.Fatalf("the children's settings were forgotten: %+v", got)
	}
}

// adultsOnlyControl refuses the children's profile, as the addon does while it
// is switched off.
type adultsOnlyControl struct{ *streamingSettingsControl }

func (c *adultsOnlyControl) ApplyLiveSettings(settings stremio.LiveSettings) error {
	if _, ok := settings.Profiles["kids"]; ok {
		return stremio.ErrLiveSettingsInvalid
	}
	return c.streamingSettingsControl.ApplyLiveSettings(settings)
}
