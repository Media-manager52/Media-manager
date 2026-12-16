package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/stremio"
)

// TestStreamingReadinessLastRunStaysWithinQueryBudget proves the readiness
// route carries the compact night-run summary from the addon's single
// readiness read and touches no database query for it.
func TestStreamingReadinessLastRunStaysWithinQueryBudget(t *testing.T) {
	owner := strings.Repeat("o", 32)
	server, err := New(Config{OwnerToken: owner, Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	finished := time.Date(2026, 12, 16, 3, 45, 0, 0, time.UTC)
	control := &fakeStremioControl{readiness: []stremio.StreamingReadiness{{
		Profile:  "main",
		LastRun:  &stremio.PremeasureRunSummary{Ready: 5, ShieldSkipped: 2, Failed: 1, Finished: &finished},
		Searches: []stremio.SearchReport{},
	}}}
	server.SetStremio(control)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/system/streaming", nil)
	request.Header.Set("Authorization", "Bearer "+owner)
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if control.readinessCalls != 1 {
		t.Fatalf("readiness reads = %d, want 1", control.readinessCalls)
	}
	var envelope struct {
		Data []struct {
			LastRun *struct {
				Ready         int        `json:"ready"`
				ShieldSkipped int        `json:"shield_skipped"`
				Failed        int        `json:"failed"`
				Finished      *time.Time `json:"finished"`
			} `json:"last_run"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data) != 1 || envelope.Data[0].LastRun == nil {
		t.Fatalf("last_run missing: %s", recorder.Body)
	}
	run := envelope.Data[0].LastRun
	if run.Ready != 5 || run.ShieldSkipped != 2 || run.Failed != 1 || run.Finished == nil || !run.Finished.Equal(finished) {
		t.Fatalf("last_run = %+v", run)
	}
}
