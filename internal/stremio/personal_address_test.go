package stremio

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// However an address is written, a person only ever gets their own address
// back, and Børn stays without the teen section.
func TestPersonalAddressNeverTurnsIntoTheSharedOne(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	child, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newTeenKidsServerWith(t, viewers)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	fetch := func(path string) (int, string, string) {
		t.Helper()
		response, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		recorder := httptest.NewRecorder()
		if _, err := recorder.Body.ReadFrom(response.Body); err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, response.Header.Get("Location"), recorder.Body.String()
	}
	own := "/" + child.Token
	_, _, plain := fetch(own + "/manifest.json")
	for _, path := range []string{
		"/" + own + "/manifest.json", own + "//manifest.json", "/." + own + "/manifest.json", own + "/x/../manifest.json",
		own + "/%2e%2e" + own + "/manifest.json", own + "/%2F/manifest.json", own + "/" + noTeenSegment + "//manifest.json",
	} {
		status, location, body := fetch(path)
		if status != http.StatusOK || location != "" {
			t.Errorf("%s: %d %q", path, status, location)
			continue
		}
		if got := manifestCatalogIDs(t, body); got != manifestCatalogIDs(t, plain) || strings.Contains(got, "unge-") {
			t.Errorf("%s: other rows: %s", path, got)
		}
	}
	for _, path := range []string{
		own, own + "/", own + "//", own + "/catalog/movie", own + "/catalog//movie", own + "/catalog/series/unge-serier-popular", own + "/stream/movie",
		own + "/meta/movie", own + "/play/file-emhe", own + "/..", own + "/../..", own + "/" + noTeenSegment, own + "/" + noTeenSegment + "/catalog/movie",
		own + "/configure/", own + "//configure", "/" + own + "/collections.json", own + "/catalog/movie/./kids-movies-popular.json",
	} {
		_, location, body := fetch(path)
		if strings.Contains(location, testToken) || strings.Contains(body, testToken) {
			t.Errorf("%s hands out the shared address: %q", path, location)
		}
		if location != "" && !strings.HasPrefix(location, own) {
			t.Errorf("%s leaves the person's own address: %q", path, location)
		}
	}
	if _, _, body := fetch(own + "//catalog/series//unge-serier-popular.json"); strings.Contains(body, "tt0388595") {
		t.Fatalf("Børn opened a teen row: %s", body)
	}
}

// A shared token the owner chose may hold characters an address, HTML and JSON
// write in another way.
func TestPersonalAddressHidesASharedTokenWithSpecialCharacters(t *testing.T) {
	const shared, own = `shared+token|with"special\characters&nøgle==`, "0123abcd"
	writer := &tokenRewriter{from: shared, to: own}
	encoded, _ := json.Marshal(map[string]string{"url": "https://x.test/" + shared + "/manifest.json"})
	page := &bytes.Buffer{}
	if err := template.Must(template.New("").Parse(`<a href="{{.}}">{{.}}</a>`)).Execute(page, "https://x.test/"+shared+"/manifest.json"); err != nil {
		t.Fatal(err)
	}
	redirect := &http.Request{URL: &url.URL{Path: "/" + shared + "/catalog/movie/"}}
	for name, text := range map[string]string{"json": string(encoded), "location": redirect.URL.String(), "query": url.QueryEscape(shared), "path": url.PathEscape(shared), "text": shared} {
		if got := string(writer.rename([]byte(text))); strings.Contains(got, "special") || strings.Contains(got, "==") || !strings.Contains(got, own) {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := string(writer.rename(page.Bytes())); strings.Contains(got, "special") || strings.Count(got, own) != 2 {
		t.Errorf("html: %s", got)
	}
}

// Only the preparation of a Usenet release is not a play. The header that says
// so must not hide the play of a file.
func TestPrepareHeaderDoesNotHideAFileFromTheLimit(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	teenager, err := viewers.add("Ida", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	tracker := newPlaybackTracker("")
	handler, err := newProfileHandler(viewers, tracker, newTeenKidsAddon(t))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	response, _ := get(t, server.URL+"/"+teenager.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=0-3", prepareOnlyHeader, "1")
	if response.StatusCode != http.StatusPartialContent {
		t.Fatalf("play: %d", response.StatusCode)
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if len(tracker.sessions) != 1 {
		t.Fatalf("the play is not counted: %d sessions", len(tracker.sessions))
	}
}
