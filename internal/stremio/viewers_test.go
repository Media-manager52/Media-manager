package stremio

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A viewer's own token opens its profile, every address in the answers names
// the viewer instead of the profile, and its playback reaches the same files.
func TestViewerTokenOpensItsProfileUnderItsOwnName(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := store.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	mommy, err := store.add("Mommy", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.add("liv", "main", nil); err != ErrViewerExists {
		t.Fatalf("duplicate name = %v", err)
	}
	if _, err := store.add("Somebody", "both", nil); err != ErrViewerInvalid {
		t.Fatalf("bad profile = %v", err)
	}
	handler, err := newProfileHandler(store, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	response, body := get(t, server.URL+"/"+liv.Token+"/manifest.json")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"`+kidsAddonID+`"`) {
		t.Fatalf("kids viewer manifest: %d %s", response.StatusCode, body)
	}
	_, page := get(t, server.URL+"/"+liv.Token+"/configure")
	if !strings.Contains(page, liv.Token+"/manifest.json") || strings.Contains(page, kidsTestToken) || strings.Contains(page, testToken) {
		t.Fatal("the viewer's page must name only the viewer's token")
	}
	response, body = get(t, server.URL+"/"+mommy.Token+"/manifest.json")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"`+addonID+`"`) || strings.Contains(body, testToken) {
		t.Fatalf("adult viewer manifest: %d", response.StatusCode)
	}
	response, body = get(t, server.URL+"/"+liv.Token+"/play/file-emhe/episode.mkv", "Range", "bytes=2-4")
	if response.StatusCode != http.StatusPartialContent || body == "" {
		t.Fatalf("viewer playback: %d %q", response.StatusCode, body)
	}
	renamed, err := store.update("Mommy", ptr("Mor"), nil, nil, nil, nil, nil)
	if err != nil || renamed.Token != mommy.Token || renamed.Name != "Mor" {
		t.Fatalf("rename = %+v, %v", renamed, err)
	}
	if _, err := store.update("Mor", ptr("liv"), nil, nil, nil, nil, nil); err != ErrViewerExists {
		t.Fatalf("rename onto another name = %v", err)
	}
	if err := store.remove("Liv"); err != nil {
		t.Fatal(err)
	}
	store.checkedAt = store.checkedAt.Add(-3 * time.Second)
	if response, _ := get(t, server.URL+"/"+liv.Token+"/manifest.json"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("a removed viewer's token must stop working, got %d", response.StatusCode)
	}
}
