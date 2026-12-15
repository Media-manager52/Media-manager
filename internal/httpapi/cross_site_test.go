package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRefuseCrossSiteBlocksOtherSitesButNotTheWebsiteOrServers(t *testing.T) {
	reached := 0
	handler := refuseCrossSite(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		reached++
		writer.WriteHeader(http.StatusNoContent)
	}))
	cases := []struct {
		name    string
		method  string
		headers map[string]string
		body    string
		want    int
	}{
		{"website POST", http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "application/json"}, `{}`, http.StatusNoContent},
		{"server without browser headers", http.MethodPost, nil, "", http.StatusNoContent},
		{"server JSON", http.MethodPut, map[string]string{"Content-Type": "application/json; charset=utf-8"}, `{}`, http.StatusNoContent},
		{"CSV upload", http.MethodPost, map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "text/csv"}, "a,b", http.StatusNoContent},
		{"cross-site read", http.MethodGet, map[string]string{"Sec-Fetch-Site": "cross-site"}, "", http.StatusNoContent},
		{"cross-site POST without body", http.MethodPost, map[string]string{"Sec-Fetch-Site": "cross-site"}, "", http.StatusForbidden},
		{"sibling subdomain DELETE", http.MethodDelete, map[string]string{"Sec-Fetch-Site": "same-site"}, "", http.StatusForbidden},
		{"old browser, other Origin", http.MethodPost, map[string]string{"Origin": "https://evil.example"}, "", http.StatusForbidden},
		{"old browser, same Origin", http.MethodPost, map[string]string{"Origin": "http://media-manager.test"}, "", http.StatusNoContent},
		{"form post", http.MethodPost, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "a=b", http.StatusUnsupportedMediaType},
		{"text/plain JSON trick", http.MethodPost, map[string]string{"Content-Type": "text/plain"}, `{"a":"="}`, http.StatusUnsupportedMediaType},
		{"multipart", http.MethodPost, map[string]string{"Content-Type": "multipart/form-data; boundary=x"}, "", http.StatusUnsupportedMediaType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := reached
			request := httptest.NewRequest(tc.method, "http://media-manager.test/api/v1/media", strings.NewReader(tc.body))
			for key, value := range tc.headers {
				request.Header.Set(key, value)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("status=%d want %d body=%s", response.Code, tc.want, response.Body.String())
			}
			if passed := reached > before; passed != (tc.want == http.StatusNoContent) {
				t.Fatalf("handler reached=%v for status %d", passed, response.Code)
			}
		})
	}
}

// TestRefuseCrossSiteGuardsNewMutatingStreamingRoutes covers S24 for the
// recently added mutating streaming/portal API routes. The three newest are
// listed in mutatingStreamingRoutes: settings PUT, self-healing ticket action
// undo and release ban create/delete. Add new mutating routes there.
func TestRefuseCrossSiteGuardsNewMutatingStreamingRoutes(t *testing.T) {
	const undoID = "0190a1b2-0000-7000-8000-000000000001"
	for _, route := range mutatingStreamingRoutes(undoID) {
		cases := []struct {
			name    string
			headers map[string]string
			body    string
			want    int
			code    string
			danish  string
		}{
			{
				"cross-site fetch",
				map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "application/json"},
				`{}`, http.StatusForbidden, "origin_rejected", expectedDanishOriginRejected,
			},
			{
				"wrong Origin",
				map[string]string{"Origin": "https://evil.example", "Content-Type": "application/json"},
				`{}`, http.StatusForbidden, "origin_rejected", expectedDanishOriginRejected,
			},
			{
				"form content without JSON",
				map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "application/x-www-form-urlencoded"},
				"a=b", http.StatusUnsupportedMediaType, "json_required", expectedDanishJSONRequired,
			},
			{
				"same-origin JSON",
				map[string]string{"Sec-Fetch-Site": "same-origin", "Content-Type": "application/json"},
				route.body, http.StatusNoContent, "", "",
			},
		}
		for _, tc := range cases {
			t.Run(route.name+"/"+tc.name, func(t *testing.T) {
				reached := 0
				handler := refuseCrossSite(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
					reached++
					writer.WriteHeader(http.StatusNoContent)
				}))
				request := httptest.NewRequest(route.method, "http://media-manager.test"+route.path, strings.NewReader(tc.body))
				for key, value := range tc.headers {
					request.Header.Set(key, value)
				}
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				if tc.code != "" {
					assertAPIError(t, response, tc.want, tc.code, tc.danish)
				} else if response.Code != tc.want {
					t.Fatalf("status=%d want %d body=%s", response.Code, tc.want, response.Body.String())
				}
				if passed := reached > 0; passed != (tc.want == http.StatusNoContent) {
					t.Fatalf("handler reached=%v for status %d", passed, response.Code)
				}
			})
		}
	}
}
