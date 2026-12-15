package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
	"github.com/media-manager/media-manager/internal/stremio"
)

// Mutating streaming/portal owner routes that must reject missing or wrong
// CSRF signals and credentials before anything changes. The three newest
// routes at time of writing are POST /<viewer token>/min-side stream_stop
// (covered in internal/stremio), PUT /api/v1/settings/streaming and POST
// /api/v1/support/tickets/{id}/actions/{actionID}/undo. Add new mutating
// streaming routes to mutatingStreamingRoutes below.
type mutatingStreamingRoute struct {
	name        string
	method      string
	path        string
	body        string
	contentType string
}

func mutatingStreamingRoutes(undoTicketID string) []mutatingStreamingRoute {
	return []mutatingStreamingRoute{
		{
			name: "streaming settings PUT", method: http.MethodPut, path: "/api/v1/settings/streaming", contentType: "application/json",
			body: `{"playback_shield":false,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"03:45"},"kids":{"measure_on_open":false,"premeasure_at":"05:30"}}}`,
		},
		{
			name: "self-healing ticket action undo", method: http.MethodPost,
			path: "/api/v1/support/tickets/" + undoTicketID + "/actions/action-1/undo",
		},
		{
			name: "release ban create", method: http.MethodPost, path: "/api/v1/streaming/release-bans", contentType: "application/json",
			body: `{"release":"Frost.2013.DANiSH.1080p","reason":"Mangler dansk tale"}`,
		},
		{
			name: "premeasure tonight", method: http.MethodPost, path: "/api/v1/system/streaming/premeasure/tonight",
		},
		{
			name: "release ban delete", method: http.MethodDelete,
			path: "/api/v1/streaming/release-bans/frost2013danish1080p",
		},
	}
}

const expectedDanishUnauthorized = "Du er ikke logget ind. Log ind igen via Cosmos, og genindlæs siden."
const expectedDanishOriginRejected = "Anmodninger fra et andet websted afvises. Brug Media Manager-siden."
const expectedDanishJSONRequired = "Send oplysningerne som JSON."

var danishErrorLine = regexp.MustCompile(`(?m)^\s*([a-z0-9_]+):\s*"([^"]*)",?\s*$`)
var danishErrorMu sync.Mutex
var danishErrorTable map[string]string

func danishErrorMessages(t *testing.T) map[string]string {
	t.Helper()
	danishErrorMu.Lock()
	defer danishErrorMu.Unlock()
	if danishErrorTable != nil {
		return danishErrorTable
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "i18n.ts"))
	if err != nil {
		t.Fatal(err)
	}
	table := map[string]string{}
	for _, match := range danishErrorLine.FindAllStringSubmatch(string(raw), -1) {
		table[match[1]] = match[2]
	}
	danishErrorTable = table
	return table
}

func assertAPIError(t *testing.T, response *httptest.ResponseRecorder, status int, code, danish string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status=%d want %d body=%s", response.Code, status, response.Body.String())
	}
	var envelope errorEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("error body is not JSON: %v body=%s", err, response.Body.String())
	}
	if envelope.Error.Code != code {
		t.Fatalf("error code=%q want %q body=%s", envelope.Error.Code, code, response.Body.String())
	}
	if danish != "" {
		if got := danishErrorMessages(t)[code]; got != danish {
			t.Fatalf("i18n Danish text for %s=%q want %q", code, got, danish)
		}
	}
}

// routeGuardControl keeps streaming settings and release bans in memory, or
// in PostgreSQL when store is set, and records what the handlers changed.
type routeGuardControl struct {
	*streamingSettingsControl
	mu    sync.Mutex
	store *postgres.Store
	bans  map[string]stremio.ReleaseBan
}

func newRouteGuardControl(store *postgres.Store) *routeGuardControl {
	return &routeGuardControl{
		streamingSettingsControl: newStreamingSettingsControl(defaultStreamingSettings()),
		store:                    store,
		bans:                     map[string]stremio.ReleaseBan{},
	}
}

func releaseBanTestKey(release string) string {
	var key strings.Builder
	for _, r := range strings.ToLower(release) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			key.WriteRune(r)
		}
	}
	return key.String()
}

func (c *routeGuardControl) ReleaseBans(ctx context.Context) ([]stremio.ReleaseBan, error) {
	if c.store != nil {
		rows, err := c.store.ReleaseBans(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]stremio.ReleaseBan, 0, len(rows))
		for _, row := range rows {
			out = append(out, stremio.ReleaseBan{Key: row.TitleKey, ReleaseKey: row.ReleaseKey, Release: row.ReleaseTitle, Reason: row.Reason, CreatedAt: row.CreatedAt})
		}
		return out, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]stremio.ReleaseBan, 0, len(c.bans))
	for _, ban := range c.bans {
		out = append(out, ban)
	}
	return out, nil
}

func (c *routeGuardControl) BanRelease(ctx context.Context, release, reason string) (stremio.ReleaseBan, error) {
	key := releaseBanTestKey(release)
	ban := stremio.ReleaseBan{Key: key, ReleaseKey: key, Release: release, Reason: reason, CreatedAt: time.Now().UTC()}
	if c.store != nil {
		err := c.store.AddReleaseBan(ctx, streamingstore.ReleaseBan{TitleKey: key, ReleaseKey: key, ReleaseTitle: release, Reason: reason}, ban.CreatedAt)
		return ban, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bans[key] = ban
	return ban, nil
}

func (c *routeGuardControl) UnbanRelease(ctx context.Context, key string) error {
	if c.store != nil {
		return c.store.RemoveReleaseBan(ctx, key)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.bans, key)
	return nil
}

func (c *routeGuardControl) memoryBanCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bans)
}

func (c *routeGuardControl) snapshot() string {
	live := c.LiveSettings()
	return fmt.Sprintf("applies=%d shield=%v main=%+v kids=%+v bans=%d",
		c.applies, live.PlaybackShield, live.Profiles["main"], live.Profiles["kids"], c.memoryBanCount())
}

type mutatingRejection struct {
	name      string
	token     string
	crossSite bool
	origin    string
	formBody  bool
	status    int
	code      string
	danish    string
}

func mutatingRejections(playerToken string) []mutatingRejection {
	return []mutatingRejection{
		{"unauthenticated", "", false, "", false, http.StatusUnauthorized, "unauthorized", expectedDanishUnauthorized},
		{"player/viewer token refused", playerToken, false, "", false, http.StatusUnauthorized, "unauthorized", expectedDanishUnauthorized},
		{"cross-site Sec-Fetch-Site", testOwnerToken, true, "", false, http.StatusForbidden, "origin_rejected", expectedDanishOriginRejected},
		{"wrong Origin", testOwnerToken, false, "https://evil.example", false, http.StatusForbidden, "origin_rejected", expectedDanishOriginRejected},
		{"form body without JSON", testOwnerToken, false, "", true, http.StatusUnsupportedMediaType, "json_required", expectedDanishJSONRequired},
	}
}

func mutatingRouteRequest(route mutatingStreamingRoute, rejection mutatingRejection) *http.Request {
	body := route.body
	if rejection.formBody {
		body = "a=b"
	}
	request := httptest.NewRequest(route.method, route.path, strings.NewReader(body))
	if rejection.crossSite {
		request.Header.Set("Sec-Fetch-Site", "cross-site")
	} else if rejection.origin != "" {
		// An old browser that sends Origin but no Sec-Fetch-Site.
		request.Header.Set("Origin", rejection.origin)
	} else {
		request.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if rejection.token != "" {
		request.Header.Set("Authorization", "Bearer "+rejection.token)
	}
	if rejection.formBody {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else if route.contentType != "" {
		request.Header.Set("Content-Type", route.contentType)
	}
	return request
}

func TestMutatingStreamingRoutesRejectUnauthenticatedWrongTokenAndCrossSite(t *testing.T) {
	playerToken := strings.Repeat("p", 32)
	control := newRouteGuardControl(nil)
	server, err := New(Config{OwnerToken: testOwnerToken, PlayerToken: playerToken, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(control)
	const undoID = "0190a1b2-0000-7000-8000-000000000001"
	for _, route := range mutatingStreamingRoutes(undoID) {
		for _, rejection := range mutatingRejections(playerToken) {
			t.Run(route.name+"/"+rejection.name, func(t *testing.T) {
				before := control.snapshot()
				response := httptest.NewRecorder()
				server.Handler().ServeHTTP(response, mutatingRouteRequest(route, rejection))
				assertAPIError(t, response, rejection.status, rejection.code, rejection.danish)
				if after := control.snapshot(); after != before {
					t.Fatalf("rejected request changed control state: before=%s after=%s", before, after)
				}
			})
		}
	}
}

func TestReleaseBanRoutesAcceptOwnerSameOriginRequest(t *testing.T) {
	playerToken := strings.Repeat("p", 32)
	control := newRouteGuardControl(nil)
	server, err := New(Config{OwnerToken: testOwnerToken, PlayerToken: playerToken, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(control)
	call := func(method, path, body, contentType string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		return response
	}
	create := call(http.MethodPost, "/api/v1/streaming/release-bans", `{"release":"Frost.2013.DANiSH.1080p","reason":"Mangler dansk tale"}`, "application/json")
	if create.Code != http.StatusCreated || !strings.Contains(create.Body.String(), `"key":"frost2013danish1080p"`) {
		t.Fatalf("create status=%d body=%s", create.Code, create.Body.String())
	}
	if bans, err := control.ReleaseBans(context.Background()); err != nil || len(bans) != 1 {
		t.Fatalf("bans=%+v err=%v", bans, err)
	}
	remove := call(http.MethodDelete, "/api/v1/streaming/release-bans/frost2013danish1080p", "", "")
	if remove.Code != http.StatusNoContent {
		t.Fatalf("delete status=%d body=%s", remove.Code, remove.Body.String())
	}
	if bans, err := control.ReleaseBans(context.Background()); err != nil || len(bans) != 0 {
		t.Fatalf("bans after delete=%+v err=%v", bans, err)
	}
}

func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func tableCounts(t *testing.T, store *postgres.Store) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range []string{"runtime_settings", "support_tickets", "streaming_release_bans"} {
		var count int
		if err := store.Pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		counts[table] = count
	}
	return counts
}

func seedMutatingRouteRows(t *testing.T, store *postgres.Store) (string, string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	if err := store.SetRuntimeSetting(ctx, streamingSettingsKey, defaultStreamingSettings(), now); err != nil {
		t.Fatal(err)
	}
	ticket, err := store.CreateSupportTicket(ctx, streamingstore.SupportTicket{
		Viewer: "Liv", Profile: "main", SessionID: "rec-liv", Title: "Frost", IMDb: "tt2294629", Kind: "movie",
		Category: "danish_audio", Message: "", Telemetry: map[string]any{},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSupportAction(ctx, ticket.ID, streamingstore.SupportAction{
		ID: "action-1", Kind: "ban_release", Status: "applied", Release: "Frost.2013.DANiSH.1080p", UndoKey: "undo-key",
		Detail: "Udgaven er skjult for denne titel, indtil du fortryder.",
	}, "Vi har skjult en udgave.", now); err != nil {
		t.Fatal(err)
	}
	if err := store.AddReleaseBan(ctx, streamingstore.ReleaseBan{
		TitleKey: "undo-key", ReleaseKey: "undo-key", ReleaseTitle: "Frost.2013.DANiSH.1080p", Reason: "automatic",
	}, now); err != nil {
		t.Fatal(err)
	}
	return ticket.ID.String(), "action-1"
}

func assertSeededRowsIntact(t *testing.T, store *postgres.Store, ticketID, actionID string) {
	t.Helper()
	ctx := context.Background()
	var saved stremio.LiveSettings
	found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved)
	if err != nil || !found || !reflect.DeepEqual(saved, defaultStreamingSettings()) {
		t.Fatalf("runtime setting changed: found=%v err=%v saved=%+v", found, err, saved)
	}
	ticket, err := store.GetSupportTicket(ctx, mustUUID(t, ticketID))
	if err != nil {
		t.Fatal(err)
	}
	foundAction := false
	for _, action := range ticket.Actions {
		if action.ID == actionID {
			foundAction = true
			if action.Status != "applied" || action.UndoneAt != nil {
				t.Fatalf("action changed: %+v", action)
			}
		}
	}
	if !foundAction {
		t.Fatalf("action %s missing from %+v", actionID, ticket.Actions)
	}
	bans, err := store.ReleaseBans(ctx)
	if err != nil || len(bans) != 1 || bans[0].TitleKey != "undo-key" {
		t.Fatalf("bans changed: %+v err=%v", bans, err)
	}
}

func TestRejectedMutatingStreamingRoutesDoNotTouchDatabaseRows(t *testing.T) {
	store := openHTTPTestStore(t)
	ticketID, actionID := seedMutatingRouteRows(t, store)
	playerToken := strings.Repeat("p", 32)
	control := newRouteGuardControl(store)
	server, err := New(Config{OwnerToken: testOwnerToken, PlayerToken: playerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(control)
	beforeCounts := tableCounts(t, store)
	beforeControl := control.snapshot()
	for _, route := range mutatingStreamingRoutes(ticketID) {
		for _, rejection := range mutatingRejections(playerToken) {
			t.Run(route.name+"/"+rejection.name, func(t *testing.T) {
				response := httptest.NewRecorder()
				server.Handler().ServeHTTP(response, mutatingRouteRequest(route, rejection))
				assertAPIError(t, response, rejection.status, rejection.code, rejection.danish)
			})
		}
	}
	if after := tableCounts(t, store); !reflect.DeepEqual(after, beforeCounts) {
		t.Fatalf("rejected requests changed row counts: before=%v after=%v", beforeCounts, after)
	}
	if after := control.snapshot(); after != beforeControl {
		t.Fatalf("rejected requests changed control: before=%s after=%s", beforeControl, after)
	}
	assertSeededRowsIntact(t, store, ticketID, actionID)
}

func TestMutatingStreamingRoutesPositiveCasesPersist(t *testing.T) {
	store := openHTTPTestStore(t)
	ticketID, actionID := seedMutatingRouteRows(t, store)
	control := newRouteGuardControl(store)
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	server.SetStremio(control)
	call := func(method, path, body, contentType string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		request.Header.Set("Authorization", "Bearer "+testOwnerToken)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		response := httptest.NewRecorder()
		server.Handler().ServeHTTP(response, request)
		return response
	}
	ctx := context.Background()

	settings := call(http.MethodPut, "/api/v1/settings/streaming",
		`{"playback_shield":false,"profiles":{"main":{"measure_on_open":true,"premeasure_at":"11:00"},"kids":{"measure_on_open":false,"premeasure_at":"06:15"}}}`, "application/json")
	if settings.Code != http.StatusOK || !strings.Contains(settings.Body.String(), `"saved":true`) || !strings.Contains(settings.Body.String(), `"playback_shield":false`) {
		t.Fatalf("settings status=%d body=%s", settings.Code, settings.Body.String())
	}
	var saved stremio.LiveSettings
	if found, err := store.RuntimeSetting(ctx, streamingSettingsKey, &saved); err != nil || !found ||
		saved.PlaybackShield || saved.Profiles["main"].PremeasureAt != "11:00" || saved.Profiles["kids"].PremeasureAt != "06:15" {
		t.Fatalf("saved settings found=%v err=%v saved=%+v", found, err, saved)
	}

	create := call(http.MethodPost, "/api/v1/streaming/release-bans", `{"release":"New.Release.2020","reason":"Mangler dansk tale"}`, "application/json")
	if create.Code != http.StatusCreated {
		t.Fatalf("ban create status=%d body=%s", create.Code, create.Body.String())
	}
	remove := call(http.MethodDelete, "/api/v1/streaming/release-bans/"+releaseBanTestKey("New.Release.2020"), "", "")
	if remove.Code != http.StatusNoContent {
		t.Fatalf("ban delete status=%d body=%s", remove.Code, remove.Body.String())
	}
	undo := call(http.MethodPost, "/api/v1/support/tickets/"+ticketID+"/actions/"+actionID+"/undo", "", "")
	if undo.Code != http.StatusOK {
		t.Fatalf("undo status=%d body=%s", undo.Code, undo.Body.String())
	}
	var undoEnvelope struct {
		Data supportTicketView `json:"data"`
	}
	if err := json.Unmarshal(undo.Body.Bytes(), &undoEnvelope); err != nil {
		t.Fatal(err)
	}
	if len(undoEnvelope.Data.Actions) != 1 || undoEnvelope.Data.Actions[0].Status != "undone" {
		t.Fatalf("undo actions=%+v", undoEnvelope.Data.Actions)
	}
	counts := tableCounts(t, store)
	if counts["runtime_settings"] != 1 || counts["support_tickets"] != 1 || counts["streaming_release_bans"] != 0 {
		t.Fatalf("row counts after positive cases = %v", counts)
	}
}
