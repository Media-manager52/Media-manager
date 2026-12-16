package webui

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var largeAsset = strings.Repeat("console.log('compressible');", 200)

func site(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/app-1.js": "js", "assets/big-1.js": largeAsset, "icon.png": "png"} {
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

func TestETagAndCompressionNegotiation(t *testing.T) {
	handler := site(t)
	identity := get(handler, http.MethodGet, "/assets/big-1.js")
	if identity.Code != http.StatusOK || identity.Body.String() != largeAsset || identity.Header().Get("Content-Encoding") != "" {
		t.Fatalf("identity asset = %d len=%d headers=%v", identity.Code, identity.Body.Len(), identity.Header())
	}
	etag := identity.Header().Get("ETag")
	if etag == "" || !strings.Contains(identity.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("asset cache headers = %v", identity.Header())
	}

	request := httptest.NewRequest(http.MethodGet, "/assets/big-1.js", nil)
	request.Header.Set("If-None-Match", etag)
	notModified := httptest.NewRecorder()
	handler.ServeHTTP(notModified, request)
	if notModified.Code != http.StatusNotModified || notModified.Body.Len() != 0 || notModified.Header().Get("ETag") != etag {
		t.Fatalf("conditional GET = %d body=%d headers=%v", notModified.Code, notModified.Body.Len(), notModified.Header())
	}

	request = httptest.NewRequest(http.MethodGet, "/assets/big-1.js", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	compressed := httptest.NewRecorder()
	handler.ServeHTTP(compressed, request)
	if compressed.Code != http.StatusOK || compressed.Header().Get("Content-Encoding") != "gzip" || compressed.Header().Get("Content-Length") != "" {
		t.Fatalf("gzip asset = %d headers=%v", compressed.Code, compressed.Header())
	}
	reader, err := gzip.NewReader(compressed.Body)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = reader.Close()
	if string(decoded) != largeAsset {
		t.Fatalf("gzip decoded length = %d, want %d", len(decoded), len(largeAsset))
	}

	request = httptest.NewRequest(http.MethodGet, "/assets/big-1.js", nil)
	request.Header.Set("Accept-Encoding", "gzip;q=0")
	refused := httptest.NewRecorder()
	handler.ServeHTTP(refused, request)
	if refused.Code != http.StatusOK || refused.Header().Get("Content-Encoding") != "" || refused.Body.Len() != len(largeAsset) {
		t.Fatalf("gzip q=0 response = %d headers=%v len=%d", refused.Code, refused.Header(), refused.Body.Len())
	}

	request = httptest.NewRequest(http.MethodHead, "/assets/big-1.js", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	head := httptest.NewRecorder()
	handler.ServeHTTP(head, request)
	if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip HEAD = %d body=%d headers=%v", head.Code, head.Body.Len(), head.Header())
	}
}
