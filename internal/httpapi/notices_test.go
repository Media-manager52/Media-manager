package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestListNoticesRequiresOwnerAndReturnsFeed(t *testing.T) {
	server, err := New(Config{OwnerToken: strings.Repeat("o", 32), Version: "test"}, &postgres.Store{})
	if err != nil {
		t.Fatal(err)
	}
	anonymous := httptest.NewRequest(http.MethodGet, "/api/v1/notices", nil)
	anonymousResponse := httptest.NewRecorder()
	server.Handler().ServeHTTP(anonymousResponse, anonymous)
	if anonymousResponse.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status=%d", anonymousResponse.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/notices", nil)
	request.Header.Set("Authorization", "Bearer "+strings.Repeat("o", 32))
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"notices"`) || !strings.Contains(response.Body.String(), `"checked_at"`) {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestOwnerNoticeSendIsClaimedOncePerDay(t *testing.T) {
	store := openHTTPTestStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	first, err := store.ClaimOwnerNoticeSend(ctx, "backup_overdue:backup", "2026-12-15", now, "notice.backup_overdue", []byte(`{"code":"backup_overdue"}`), "owner_notice", "")
	if err != nil || !first {
		t.Fatalf("first claim = %t, err=%v", first, err)
	}
	second, err := store.ClaimOwnerNoticeSend(ctx, "backup_overdue:backup", "2026-12-15", now, "notice.backup_overdue", []byte(`{"code":"backup_overdue"}`), "owner_notice", "")
	if err != nil || second {
		t.Fatalf("second claim = %t, err=%v; want deduplicated", second, err)
	}
	nextDay, err := store.ClaimOwnerNoticeSend(ctx, "backup_overdue:backup", "2026-12-16", now, "notice.backup_overdue", []byte(`{"code":"backup_overdue"}`), "owner_notice", "")
	if err != nil || !nextDay {
		t.Fatalf("next day claim = %t, err=%v", nextDay, err)
	}
	var events int
	if err := store.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='notice.backup_overdue'`).Scan(&events); err != nil || events != 2 {
		t.Fatalf("audit events = %d, err=%v; want 2", events, err)
	}
}
