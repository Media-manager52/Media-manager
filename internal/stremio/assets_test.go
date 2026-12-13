package stremio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAssetsArePublicAndBadgeImagesExist(t *testing.T) {
	a := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://addon.example"}, nil, cinemeta{})
	handler, err := newProfileHandler(nil, nil, a)
	if err != nil {
		t.Fatal(err)
	}
	// The profile router in front of the routes, as in production.
	server := httptest.NewServer(handler)
	defer server.Close()
	for path, want := range map[string]int{
		"/assets/logo.png":                200,
		"/assets/badges/anbefalet.png":    200,
		"/assets/badges/dansk-tekst.png":  200,
		"/assets/badges/ddplus.png":       200,
		"/assets/badges/webdl.png":        200,
		"/assets/badges/engelsk-tale.png": 200,
		"/assets/badges/bibliotek.png":    200,
		"/assets/badges/saesonpakke.png":  200,
		"/assets/badges/mindre-fil.png":   200,
		"/assets/":                        404,
		"/assets/badges/":                 404,
		"/assets/../addon.go":             404,
		"/assets/missing.png":             404,
	} {
		if response, _ := get(t, server.URL+path); response.StatusCode != want {
			t.Errorf("%s: %d want %d", path, response.StatusCode, want)
		}
	}
	var rules struct {
		Filters []struct{ Name, Pattern, ImageURL string }
	}
	raw, _ := assetFiles.ReadFile("assets/badges.json")
	if err := json.Unmarshal(raw, &rules); err != nil || len(rules.Filters) == 0 {
		t.Fatalf("badges.json: %v", err)
	}
	for _, f := range rules.Filters {
		if _, err := assetFiles.ReadFile(strings.TrimPrefix(f.ImageURL, "/")); err != nil || !strings.HasPrefix(f.ImageURL, "/badges/") && !strings.HasPrefix(f.ImageURL, "/assets/badges/") {
			t.Errorf("%s: image %s: %v", f.Name, f.ImageURL, err)
		}
	}
	if resp, body := get(t, server.URL+"/assets/badges/badges.json"); resp.Header.Get("Cache-Control") != "public, no-cache" || !strings.Contains(body, `"imageURL": "https://addon.example/assets/badges/dansk-tekst.png?v=`+badgeAssetVersion+`"`) {
		t.Fatalf("served rules: %s", body)
	}
	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	if !strings.Contains(body, `"logo":"https://addon.example/assets/logo.png"`) {
		t.Fatalf("manifest logo: %s", body)
	}
}
