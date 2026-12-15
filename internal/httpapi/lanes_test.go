package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/settings"
	"github.com/media-manager/media-manager/internal/stremio"
)

func laneCall(server *Server, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testOwnerToken)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

func TestBackgroundLaneIDsMatchStremioScheduler(t *testing.T) {
	if settings.LanePremeasure != stremio.LanePremeasure || settings.LaneExplore != stremio.LaneExplore || settings.LaneCatalogRefresh != stremio.LaneCatalogRefresh {
		t.Fatalf("lane ids drifted: settings=%s,%s,%s stremio=%s,%s,%s",
			settings.LanePremeasure, settings.LaneExplore, settings.LaneCatalogRefresh,
			stremio.LanePremeasure, stremio.LaneExplore, stremio.LaneCatalogRefresh)
	}
}

func TestBackgroundLaneAPIRejectsProtectedLanes(t *testing.T) {
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{settings.LaneBackup, settings.LaneNotification, settings.LaneCleanup} {
		for _, paused := range []string{"true", "false"} {
			response := laneCall(server, http.MethodPatch, "/api/v1/system/lanes/"+id, `{"paused":`+paused+`}`)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"code":"lane_protected"`) {
				t.Fatalf("PATCH %s paused=%s: status=%d body=%s", id, paused, response.Code, response.Body)
			}
		}
	}
	response := laneCall(server, http.MethodPatch, "/api/v1/system/lanes/nope", `{"paused":true}`)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"code":"not_found"`) {
		t.Fatalf("unknown lane: status=%d body=%s", response.Code, response.Body)
	}
	for _, body := range []string{"", "{", `{}`, `{"paused":`} {
		response := laneCall(server, http.MethodPatch, "/api/v1/system/lanes/"+settings.LanePremeasure, body)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), `"code":"invalid_json"`) {
			t.Fatalf("bad body %q: status=%d body=%s", body, response.Code, response.Body)
		}
	}
}

// TestBackgroundLaneAPIPersistsPausedStateAcrossRestart proves the owner's
// pause survives a fresh handler reading the same runtime_settings store, and
// that protected lanes always report not paused.
func TestBackgroundLaneAPIPersistsPausedStateAcrossRestart(t *testing.T) {
	store := openHTTPTestStore(t)
	server, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	get := laneCall(server, http.MethodGet, "/api/v1/system/lanes", "")
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"id":"premeasure"`) || strings.Contains(get.Body.String(), `"paused":true`) {
		t.Fatalf("initial GET lanes status=%d body=%s", get.Code, get.Body)
	}
	pause := laneCall(server, http.MethodPatch, "/api/v1/system/lanes/premeasure", `{"paused":true}`)
	if pause.Code != http.StatusOK || !strings.Contains(pause.Body.String(), `"paused":true`) {
		t.Fatalf("pause status=%d body=%s", pause.Code, pause.Body)
	}

	restarted, err := New(Config{OwnerToken: testOwnerToken, Version: "test"}, store)
	if err != nil {
		t.Fatal(err)
	}
	restartGet := laneCall(restarted, http.MethodGet, "/api/v1/system/lanes", "")
	if restartGet.Code != http.StatusOK || !strings.Contains(restartGet.Body.String(), `"id":"premeasure","pausable":true,"paused":true`) {
		t.Fatalf("restarted GET lanes status=%d body=%s", restartGet.Code, restartGet.Body)
	}
	if strings.Contains(restartGet.Body.String(), `"id":"backup","pausable":false,"paused":true`) {
		t.Fatalf("protected lane reported paused: %s", restartGet.Body)
	}
	resume := laneCall(restarted, http.MethodPatch, "/api/v1/system/lanes/premeasure", `{"paused":false}`)
	if resume.Code != http.StatusOK || !strings.Contains(resume.Body.String(), `"paused":false`) {
		t.Fatalf("resume status=%d body=%s", resume.Code, resume.Body)
	}
}
