package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
)

func TestStreamingHealthValidationAndAuth(t *testing.T) {
	owner := strings.Repeat("o", 32)
	player := strings.Repeat("p", 32)
	server, err := New(Config{
		OwnerToken:     owner,
		PlayerToken:    player,
		Version:        "test",
		StreamPreparer: &acquisition.StreamPreparer{},
	}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}

	// Missing token is refused.
	unauth := httptest.NewRequest(http.MethodGet, "/api/v1/streaming/health?path="+url.QueryEscape("/nuvio/release/file.mkv"), nil)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, unauth)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	// Invalid or non-canonical paths are rejected with 400.
	for _, bad := range []string{"", "relative/file.mkv", "/../etc/passwd", "/"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/streaming/health?path="+url.QueryEscape(bad), nil)
		req.Header.Set("Authorization", "Bearer "+player)
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_streaming_path") {
			t.Fatalf("path %q: status=%d body=%s, want 400 invalid_streaming_path", bad, rec.Code, rec.Body.String())
		}
	}

	// Valid path with player token reaches the handler and reports 503 when
	// stream preparation is unconfigured.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/streaming/health?path="+url.QueryEscape("/nuvio/release/file.mkv"), nil)
	req.Header.Set("Authorization", "Bearer "+player)
	rec = httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "streaming_preparation_unavailable") {
		t.Fatalf("unconfigured status=%d body=%s, want 503 streaming_preparation_unavailable", rec.Code, rec.Body.String())
	}
}
