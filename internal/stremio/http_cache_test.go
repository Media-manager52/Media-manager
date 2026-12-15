package stremio

import (
	"net/http"
	"testing"
)

func TestManifestAndCatalogUseETagAndConditionalRequests(t *testing.T) {
	mm, root := fixture(t)
	server, _ := newTestAddon(t, mm, root)
	manifestURL := server.URL + "/" + testToken + "/manifest.json"
	catalogURL := server.URL + "/" + testToken + "/catalog/movie/mm-movies.json"

	response, manifestBody := get(t, manifestURL)
	manifestETag := response.Header.Get("ETag")
	if response.StatusCode != http.StatusOK || manifestBody == "" || manifestETag == "" {
		t.Fatalf("manifest: status %d etag %q body %q", response.StatusCode, manifestETag, manifestBody)
	}
	if got := response.Header.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("manifest Cache-Control = %q", got)
	}

	response, catalogBody := get(t, catalogURL)
	catalogETag := response.Header.Get("ETag")
	if response.StatusCode != http.StatusOK || catalogBody == "" || catalogETag == "" {
		t.Fatalf("catalog: status %d etag %q body %q", response.StatusCode, catalogETag, catalogBody)
	}
	if got := response.Header.Get("Cache-Control"); got != "private, max-age=300" {
		t.Fatalf("catalog Cache-Control = %q", got)
	}
	if manifestETag == catalogETag {
		t.Fatal("manifest and catalog with different bodies must have different ETags")
	}

	response, body := get(t, manifestURL, "If-None-Match", manifestETag)
	if response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("conditional manifest: status %d body %q", response.StatusCode, body)
	}
	if response.Header.Get("ETag") != manifestETag {
		t.Fatalf("304 ETag = %q, want %q", response.Header.Get("ETag"), manifestETag)
	}
	if got := response.Header.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("304 manifest Cache-Control = %q", got)
	}

	response, body = get(t, catalogURL, "If-None-Match", "W/"+catalogETag)
	if response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("weak conditional catalog: status %d body %q", response.StatusCode, body)
	}

	response, body = get(t, manifestURL, "If-None-Match", `"other", `+manifestETag)
	if response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("list conditional manifest: status %d body %q", response.StatusCode, body)
	}

	response, body = get(t, manifestURL, "If-None-Match", `"other"`)
	if response.StatusCode != http.StatusOK || body != manifestBody {
		t.Fatalf("non-matching conditional manifest: status %d body %q", response.StatusCode, body)
	}

	response, body = get(t, manifestURL, "If-None-Match", "*")
	if response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("star conditional manifest: status %d body %q", response.StatusCode, body)
	}
}

func TestResponseETagIsScopedToToken(t *testing.T) {
	body := []byte(`{"metas":[]}`)
	first := responseETag("token-a", body)
	second := responseETag("token-b", body)
	if first == second {
		t.Fatal("identical bodies under different tokens must not share an ETag")
	}
	if first != responseETag("token-a", body) {
		t.Fatal("ETag must be stable for the same token and body")
	}
	if !etagMatches(`"other", `+first, first) {
		t.Fatal("matching ETag in a list was not recognized")
	}
	if etagMatches(`"other"`, first) {
		t.Fatal("non-matching ETag was accepted")
	}
}

func TestKidsManifestCacheIsPrivate(t *testing.T) {
	server, _ := newKidsAddon(t)
	url := server.URL + "/" + testToken + "/manifest.json"
	response, _ := get(t, url)
	etag := response.Header.Get("ETag")
	if response.StatusCode != http.StatusOK || etag == "" {
		t.Fatalf("kids manifest: status %d etag %q", response.StatusCode, etag)
	}
	if got := response.Header.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("kids manifest Cache-Control = %q", got)
	}
	response, body := get(t, url, "If-None-Match", etag)
	if response.StatusCode != http.StatusNotModified || body != "" {
		t.Fatalf("conditional kids manifest: status %d body %q", response.StatusCode, body)
	}
}
