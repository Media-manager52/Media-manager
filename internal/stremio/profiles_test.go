package stremio

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const kidsTestToken = "kids-0123456789abcdef0123456789abcdef"

func TestOneServerServesIsolatedProfilesAndExistingURLs(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	kids.cfg.AddonToken = kidsTestToken
	kids.cfg.UsenetEnabled, kids.cfg.UsenetStateDir = true, t.TempDir()
	kids.usenet = newUsenet(kids)
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot, UsenetEnabled: true, UsenetStateDir: t.TempDir()}, kids.mm, cinemeta{})
	handler, err := newProfileHandler(nil, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	for token, wantID := range map[string]string{testToken: addonID, kidsTestToken: kidsAddonID} {
		response, body := get(t, server.URL+"/"+token+"/manifest.json")
		if response.StatusCode != 200 || !strings.Contains(body, `"id":"`+wantID+`"`) {
			t.Fatalf("manifest: %d %s", response.StatusCode, body)
		}
		for _, id := range []string{"history-movies", "history-series"} {
			if strings.Contains(body, `"id":"`+id+`"`) {
				t.Fatalf("profile %s advertises the player’s continue row %s", wantID, id)
			}
		}
		_, page := get(t, server.URL+"/"+token+"/configure")
		other := testToken
		if token == testToken {
			other = kidsTestToken
		}
		if !strings.Contains(page, token+"/manifest.json") || strings.Contains(page, other) || strings.Contains(page, "ZgotmplZ") {
			t.Fatal("setup page leaks another profile or has broken links")
		}
	}
	for _, endpoint := range []string{
		"/bad-token/manifest.json", "/" + kidsTestToken + "/request/movie/tt0133093",
		"/" + kidsTestToken + "/catalog/movie/mm-movies.json", "/" + kidsTestToken + "/play/file-matrix/movie.mkv",
		"/" + kidsTestToken + "/meta/movie/tt0133093.json", "/" + kidsTestToken + "/usenet/" + choiceID,
	} {
		response, _ := get(t, server.URL+endpoint)
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s returned %d", endpoint, response.StatusCode)
		}
	}
	// A movie in the kids snapshot has usable metadata even if providers are down.
	response, body := get(t, server.URL+"/"+kidsTestToken+"/meta/movie/tt0000001.json")
	if response.StatusCode != 200 || !strings.Contains(body, "Rasmus Klump") {
		t.Fatalf("kids metadata: %d %s", response.StatusCode, body)
	}
	response, body = get(t, server.URL+"/"+kidsTestToken+"/play/file-emhe/episode.mkv", "Range", "bytes=2-4")
	if response.StatusCode != 206 || body != "234" {
		t.Fatalf("allowed kids library range: %d %s", response.StatusCode, body)
	}
	// A prepared selection persists its title identity and remains scoped after restart.
	prepared := preparedStream{URL: "/media-manager/matrix/The.Matrix.1999.mkv", At: time.Now(), Target: &target{Kind: "movie", IMDb: "tt0000001"}}
	if err := kids.usenet.save(choiceID, &prepared); err != nil {
		t.Fatal(err)
	}
	if err := owner.usenet.save(choiceID, &preparedStream{URL: prepared.URL, At: time.Now(), Target: &target{Kind: "movie", IMDb: "tt0133093"}}); err != nil {
		t.Fatal(err)
	}
	kids.usenet = newUsenet(kids)
	response, body = get(t, server.URL+"/"+kidsTestToken+"/usenet/"+choiceID, "Range", "bytes=2-4")
	if response.StatusCode != 206 || body != "234" {
		t.Fatalf("restarted kids stream: %d %s", response.StatusCode, body)
	}
	prepared.Target = &target{Kind: "movie", IMDb: "tt0133093"}
	if err := kids.usenet.save(choiceID, &prepared); err != nil {
		t.Fatal(err)
	}
	response, _ = get(t, server.URL+"/"+kidsTestToken+"/usenet/"+choiceID)
	if response.StatusCode != 404 {
		t.Fatalf("no longer approved preparation returned %d", response.StatusCode)
	}
}

func TestProfileValidationRejectsSharedTokensAndStateAndMissingAllowlist(t *testing.T) {
	owner := config{AddonToken: testToken, PublicBaseURL: "https://example.test", UsenetEnabled: true, UsenetStateDir: t.TempDir()}
	kids := owner
	kids.KidsMode, kids.AddonToken, kids.UsenetStateDir = true, kidsTestToken, t.TempDir()
	if err := validateProfiles([]config{owner, kids}); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*config){
		func(c *config) { c.AddonToken = owner.AddonToken },
		func(c *config) { c.UsenetStateDir = owner.UsenetStateDir },
		func(c *config) { c.PublicBaseURL = "https://example.test/?secret=bad" },
	} {
		bad := kids
		mutate(&bad)
		if err := validateProfiles([]config{owner, bad}); err == nil {
			t.Fatal("unsafe profile config accepted")
		}
	}
	if _, err := newProfileHandler(nil, nil, newAddon(owner, nil, cinemeta{}), newAddon(kids, nil, cinemeta{})); err == nil {
		t.Fatal("missing kids allowlist accepted")
	}
}

func TestProfileConfigUsesIndependentCredentialsAndState(t *testing.T) {
	for key, value := range map[string]string{"ADDON_TOKEN": testToken, "PUBLIC_BASE_URL": "https://example.test", "MM_OWNER_TOKEN": "test-owner", "KIDS_ENABLED": "true", "KIDS_ADDON_TOKEN": kidsTestToken, "KIDS_MODE": "false", "USENET_ENABLED": "true", "USENET_STATE_DIR": "/state", "KIDS_USENET_STATE_DIR": "/state-kids", "PLEX_SHARE_URL": "https://plex.example.test", "PLEX_SHARE_TOKEN": "test-share"} {
		t.Setenv("STREMIO_"+key, value)
	}
	profiles, err := loadProfileConfigs(Options{})
	if err != nil || len(profiles) != 2 {
		t.Fatalf("configs=%v err=%v", len(profiles), err)
	}
	if profiles[1].PlexShareURL != "" || profiles[1].AddonToken == profiles[0].AddonToken || profiles[1].UsenetStateDir == profiles[0].UsenetStateDir {
		t.Fatal("profile credentials or state were shared")
	}
	t.Setenv("STREMIO_KIDS_ADDON_TOKEN", "")
	if _, err := loadProfileConfigs(Options{}); err == nil {
		t.Fatal("missing kids token fell back to owner")
	}
}

func TestProfileLogsRedactEveryToken(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	handler := logProfileRequests(func() []string { return []string{testToken, kidsTestToken} }, http.NotFoundHandler())
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/"+testToken+"/"+kidsTestToken+"?secret="+testToken, nil))
	if strings.Contains(output.String(), testToken) || strings.Contains(output.String(), kidsTestToken) {
		t.Fatal("profile token leaked into logs")
	}
}

func TestPreparedSelectionPersistsItsTarget(t *testing.T) {
	a := newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
	target := target{Kind: "movie", IMDb: "tt0000001"}
	if err := a.usenet.save(choiceID, &preparedStream{URL: "/nuvio/approved/movie.mkv", At: time.Now(), Target: &target}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(a.cfg.UsenetStateDir, choiceID+".json"))
	var saved preparedStream
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Target == nil || *saved.Target != target {
		t.Fatal("prepared identity lost")
	}
}
