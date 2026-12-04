package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func site(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/app-1.js": "js", "icon.png": "png"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	api := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusTeapot)
		_, _ = writer.Write([]byte("api " + request.Method + " " + request.URL.Path))
	})
	return New(root, api)
}

func get(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, target, nil))
	return recorder
}

func TestAPIPathsAndWritesGoToTheAPI(t *testing.T) {
	handler := site(t)
	for _, target := range []string{"/api/v1/setup/status", "/api/unknown", "/health/ready", "/radarr/api/v3/movie", "/sonarr4k/api/v3/series", "/api"} {
		if response := get(handler, http.MethodGet, target); response.Code != http.StatusTeapot {
			t.Errorf("GET %s = %d %q, want the API", target, response.Code, response.Body.String())
		}
	}
	if response := get(handler, http.MethodPost, "/kom-i-gang"); response.Code != http.StatusTeapot {
		t.Errorf("POST on a page = %d, want the API to answer", response.Code)
	}
}

func TestClientRoutesGetIndexAndAssetsAreCached(t *testing.T) {
	handler := site(t)
	for _, target := range []string{"/", "/kom-i-gang", "/indstillinger/usenet-servere"} {
		response := get(handler, http.MethodGet, target)
		if response.Code != http.StatusOK || response.Body.String() != "<html>app</html>" {
			t.Fatalf("GET %s = %d %q, want index.html", target, response.Code, response.Body.String())
		}
		if response.Header().Get("Cache-Control") != "no-cache" || response.Header().Get("Content-Security-Policy") != ContentSecurityPolicy {
			t.Fatalf("GET %s headers = %v", target, response.Header())
		}
	}
	asset := get(handler, http.MethodGet, "/assets/app-1.js")
	if asset.Code != http.StatusOK || asset.Body.String() != "js" || !strings.Contains(asset.Header().Get("Cache-Control"), "immutable") || asset.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("asset = %d %q %v", asset.Code, asset.Body.String(), asset.Header())
	}
	if head := get(handler, http.MethodHead, "/icon.png"); head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != "3" {
		t.Fatalf("HEAD = %d %q %v", head.Code, head.Body.String(), head.Header())
	}
}

func TestMissingFilesAndEscapesAreNotFound(t *testing.T) {
	handler := site(t)
	for _, target := range []string{"/missing.js", "/assets/../../etc/passwd.txt", "/%2e%2e/secret.txt"} {
		if response := get(handler, http.MethodGet, target); response.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, response.Code, response.Body.String())
		}
	}
}

// The Go server and web/server.mjs must send the same policy.
func TestPolicyMatchesTheNodeServer(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "web", "server.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)contentSecurityPolicy = \[(.*?)\]\.join\("; "\)`).FindSubmatch(source)
	if block == nil {
		t.Fatal("contentSecurityPolicy not found in web/server.mjs")
	}
	var parts []string
	for _, match := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(block[1], -1) {
		parts = append(parts, string(match[1]))
	}
	if got := strings.Join(parts, "; "); got != ContentSecurityPolicy {
		t.Fatalf("web/server.mjs policy\n%s\ndiffers from\n%s", got, ContentSecurityPolicy)
	}
}
