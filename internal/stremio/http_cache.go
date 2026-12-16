package stremio

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
)

type responseCacheKind int

const (
	responseCacheManifest responseCacheKind = iota
	responseCacheCatalog
)

func cacheResponse(next http.HandlerFunc, kind responseCacheKind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		recorder := &bufferedResponse{header: make(http.Header)}
		next(recorder, r)

		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		if status != http.StatusOK {
			copyHeader(w.Header(), recorder.header)
			w.WriteHeader(status)
			if r.Method != http.MethodHead {
				_, _ = w.Write(recorder.body.Bytes())
			}
			return
		}

		body := recorder.body.Bytes()
		etag := responseETag(r.PathValue("token"), body)
		header := recorder.header
		header.Set("ETag", etag)
		header.Set("Cache-Control", cacheControlFor(kind))
		noStore := header.Get(noStoreHeader) != ""
		degraded := header.Get(degradedHeader) != ""
		header.Del(noStoreHeader)
		header.Del(degradedHeader)
		if noStore {
			header.Set("Cache-Control", "no-store")
		} else if degraded {
			// A partial answer is cached no longer than the failure window.
			header.Set("Cache-Control", "private, max-age="+strconv.Itoa(rowFailureMaxAge))
		}
		// Replace any cache metadata the JSON helper added.
		header.Del("Expires")
		header.Del("Pragma")

		if etagMatches(strings.Join(r.Header.Values("If-None-Match"), ","), etag) {
			header.Del("Content-Length")
			header.Del("Content-Type")
			copyHeader(w.Header(), header)
			w.WriteHeader(http.StatusNotModified)
			return
		}

		header.Set("Content-Length", strconv.Itoa(len(body)))
		copyHeader(w.Header(), header)
		w.WriteHeader(status)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	}
}

func cacheControlFor(kind responseCacheKind) string {
	if kind == responseCacheManifest {
		return "private, max-age=60"
	}
	return "private, max-age=300"
}

func responseETag(token string, body []byte) string {
	digest := sha256.New()
	_, _ = digest.Write([]byte(token))
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write(body)
	return `"` + hex.EncodeToString(digest.Sum(nil)) + `"`
}

func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "" {
		return false
	}
	for _, candidate := range strings.Split(ifNoneMatch, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func copyHeader(dst, src http.Header) {
	for key, values := range src {
		dst[key] = append([]string(nil), values...)
	}
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}
