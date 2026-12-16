// Package webui serves the built website from the API process, for installs
// that run Media Manager as one service behind one address (the Cosmos
// market app). It is the Go twin of web/server.mjs: same files, same client
// route fallback and the same security headers. API paths always go to the
// API, so a missing API route answers as the API does instead of with the
// website.
package webui

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ContentSecurityPolicy must match contentSecurityPolicy in web/server.mjs.
const ContentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: https://image.tmdb.org https://artworks.thetvdb.com https://*.thetvdb.com https://us.simkl.in https://images.metahub.space https://r2.thesportsdb.com https://www.thesportsdb.com; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"frame-ancestors 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"object-src 'none'"

// apiPrefixes are the paths the API answers; everything else is the website.
var apiPrefixes = []string{"/api/", "/health/", "/radarr/", "/sonarr/", "/radarr4k/", "/sonarr4k/"}

var contentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".webp":  "image/webp",
	".ico":   "image/x-icon",
	".json":  "application/json",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

// New returns a handler that serves root (the built web/dist folder) and
// passes API paths and every non-GET request to api.
func New(root string, api http.Handler) http.Handler {
	files, openErr := os.OpenRoot(root)
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if isAPIPath(request.URL.Path) || (request.Method != http.MethodGet && request.Method != http.MethodHead) {
			api.ServeHTTP(writer, request)
			return
		}
		header := writer.Header()
		header.Set("Content-Security-Policy", ContentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cross-Origin-Opener-Policy", "same-origin")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if openErr != nil {
			http.Error(writer, "UI build missing", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+request.URL.Path), "/")
		file, size, modTime, ok := openFile(files, name)
		isAsset := ok && strings.HasPrefix(name, "assets/")
		if !ok {
			// Unknown file-like paths are a real 404; everything else is a client route.
			if filepath.Ext(name) != "" {
				header.Set("Content-Type", "text/plain; charset=utf-8")
				writer.WriteHeader(http.StatusNotFound)
				_, _ = writer.Write([]byte("Not found"))
				return
			}
			name = "index.html"
			if file, size, modTime, ok = openFile(files, name); !ok {
				http.Error(writer, "UI build missing", http.StatusServiceUnavailable)
				return
			}
		}
		defer file.Close()
		contentType, known := contentTypes[filepath.Ext(name)]
		if !known {
			contentType = "application/octet-stream"
		}
		etag := fmt.Sprintf(`W/"%x-%x"`, size, modTime.UnixNano())
		compressible := size >= 1024 && compressibleType(contentType)
		if compressible {
			header.Add("Vary", "Accept-Encoding")
		}
		header.Set("ETag", etag)
		// Hashed assets never change; the HTML must always be revalidated.
		if isAsset {
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			header.Set("Cache-Control", "no-cache")
		}
		if etagMatches(request.Header.Get("If-None-Match"), etag) {
			writer.WriteHeader(http.StatusNotModified)
			return
		}
		gzipEncoding := compressible && acceptsGzip(request.Header.Get("Accept-Encoding"))
		header.Set("Content-Type", contentType)
		if gzipEncoding {
			header.Set("Content-Encoding", "gzip")
		} else {
			header.Set("Content-Length", strconv.FormatInt(size, 10))
		}
		writer.WriteHeader(http.StatusOK)
		if request.Method == http.MethodHead {
			return
		}
		if gzipEncoding {
			encoded := gzip.NewWriter(writer)
			_, _ = io.Copy(encoded, file)
			_ = encoded.Close()
			return
		}
		_, _ = file.WriteTo(writer)
	})
}

func compressibleType(contentType string) bool {
	for _, prefix := range []string{"text/", "application/json", "image/svg+xml"} {
		if strings.HasPrefix(contentType, prefix) {
			return true
		}
	}
	return false
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		encoding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			name, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(name), "q") {
				continue
			}
			quality, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			return err == nil && quality > 0
		}
		return true
	}
	return false
}

func etagMatches(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" {
		return false
	}
	if header == "*" {
		return true
	}
	want := strings.TrimPrefix(etag, "W/")
	for _, candidate := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(candidate), "W/") == want {
			return true
		}
	}
	return false
}

func isAPIPath(urlPath string) bool {
	for _, prefix := range apiPrefixes {
		if strings.HasPrefix(urlPath, prefix) || urlPath == strings.TrimSuffix(prefix, "/") {
			return true
		}
	}
	return false
}

// openFile opens a regular file inside root; os.Root refuses paths that
// leave it, including through symlinks.
func openFile(root *os.Root, name string) (*os.File, int64, time.Time, bool) {
	if name == "" || name == "." {
		return nil, 0, time.Time{}, false
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, 0, time.Time{}, false
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, 0, time.Time{}, false
	}
	return file, info.Size(), info.ModTime(), true
}
