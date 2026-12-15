package stremio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newViewerLinksServer serves the adult and kids profiles through the profile
// router, the way production serves personal viewer links.
func newViewerLinksServer(t *testing.T, viewers *viewerStore, tracker *playbackTracker, kids *addon) *httptest.Server {
	t.Helper()
	kids.cfg.AddonToken = kidsTestToken
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test", AltMountRoot: kids.cfg.AltMountRoot}, kids.mm, cinemeta{})
	owner.watchlist = kids.watchlist
	handler, err := newProfileHandler(viewers, tracker, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func TestViewerNewAddressInvalidatesOldOneAtOnce(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newViewerLinksServer(t, viewers, nil, kids)
	old := liv.Token
	rotatePaths := []string{"/manifest.json", "/stream/series/tt0388595:5:13.json", "/" + portalSegment}
	for _, suffix := range rotatePaths {
		if response, _ := get(t, server.URL+"/"+old+suffix); response.StatusCode != http.StatusOK {
			t.Fatalf("old address %s status %d before rotating", suffix, response.StatusCode)
		}
	}

	rotated, err := viewers.rotate("Liv")
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Token == old || rotated.Name != "Liv" {
		t.Fatalf("rotated = %+v, old token %q", rotated, old)
	}
	for _, suffix := range rotatePaths {
		if response, _ := get(t, server.URL+"/"+old+suffix); response.StatusCode != http.StatusNotFound {
			t.Fatalf("old address %s still works after rotating: %d", suffix, response.StatusCode)
		}
	}

	response, body := get(t, server.URL+"/"+rotated.Token+"/manifest.json")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"id":"`+kidsAddonID+`"`) || strings.Contains(body, old) {
		t.Fatalf("new manifest: %d %s", response.StatusCode, body)
	}
	response, body = get(t, server.URL+"/"+rotated.Token+"/stream/series/tt0388595:5:13.json")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "/play/file-emhe/") || !strings.Contains(body, rotated.Token) || strings.Contains(body, old) {
		t.Fatalf("new streams: %d %s", response.StatusCode, body)
	}
	response, body = get(t, server.URL+"/"+rotated.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Hej Liv") || !strings.Contains(body, rotated.Token+"/manifest.json") {
		t.Fatalf("new Min side: %d", response.StatusCode)
	}
}

func TestGuestPassWorksUntilExpiresAtAndStopsRightAfter(t *testing.T) {
	_, mm, kids := newKidsAddonWithService(t)
	mm.files["file-emhe"] = mm.details["m-emhe"]["files"].([]any)[0].(map[string]any)
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	end := time.Now().Add(time.Second)
	guest, err := viewers.add("Gæst", "kids", &end)
	if err != nil {
		t.Fatal(err)
	}
	server := newViewerLinksServer(t, viewers, nil, kids)
	guestPaths := []string{"/manifest.json", "/stream/series/tt0388595:5:13.json", "/" + portalSegment}
	for _, suffix := range guestPaths {
		if response, _ := get(t, server.URL+"/"+guest.Token+suffix); response.StatusCode != http.StatusOK {
			t.Fatalf("active guest pass %s status %d", suffix, response.StatusCode)
		}
	}
	if guest.expired(end.Add(-time.Nanosecond)) || !guest.expired(end) {
		t.Fatalf("expires_at boundary: before=%v at=%v", guest.expired(end.Add(-time.Nanosecond)), guest.expired(end))
	}

	time.Sleep(time.Until(end) + 20*time.Millisecond)
	if _, ok := viewers.lookup(guest.Token); ok {
		t.Fatal("ended guest pass still resolves")
	}
	for _, suffix := range guestPaths {
		if response, _ := get(t, server.URL+"/"+guest.Token+suffix); response.StatusCode != http.StatusNotFound {
			t.Fatalf("ended guest pass %s status %d", suffix, response.StatusCode)
		}
	}
	if list := viewers.list(); len(list) != 1 || list[0].ExpiresAt == nil {
		t.Fatalf("owner lost the guest viewer: %+v", list)
	}
}

func TestRenamingViewerKeepsHistoryAndMinListe(t *testing.T) {
	viewers, err := newViewerStoreWithBackend(context.Background(), filepath.Join(t.TempDir(), "viewers.json"), &memoryViewerBackend{})
	if err != nil {
		t.Fatal(err)
	}
	liv, err := viewers.add("Liv", "kids", nil)
	if err != nil || liv.ID == "" {
		t.Fatalf("add Liv = %+v, %v", liv, err)
	}
	now := time.Now()
	tracker := newPlaybackTracker("")
	tracker.history = []PlaybackSession{{
		ID: "watch-1", ViewerID: liv.ID, Viewer: "Liv", Profile: "kids",
		Kind: "movie", Title: "Frost", IMDb: "tt2294629",
		SizeBytes: 100, PositionBytes: 95, StartedAt: now.Add(-2 * time.Hour), LastActivity: now.Add(-time.Hour),
	}}
	list := &memoryWatchlist{items: map[string][]WatchItem{
		liv.ID: {{IMDb: "tt0000001", Kind: "movie", Title: "Rasmus Klump", Year: 2026}},
	}}
	_, _, kids := newKidsAddonWithService(t)
	kids.watchlist = list
	server := newViewerLinksServer(t, viewers, tracker, kids)

	links := &Server{
		viewers: viewers, tracker: tracker,
		bases: map[string]string{"main": "https://owner.example.test", "kids": "https://kids.example.test"},
	}
	renamed, err := links.UpdateViewer("Liv", ptr("Mor"), nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != "Mor" || renamed.Profile != "kids" || !strings.Contains(renamed.ManifestURL, liv.Token) || !strings.Contains(renamed.PortalURL, liv.Token) {
		t.Fatalf("renamed = %+v", renamed)
	}

	response, body := get(t, server.URL+"/"+liv.Token+"/"+portalSegment)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, "Hej Mor") || !strings.Contains(body, "Frost") || !strings.Contains(body, "Rasmus Klump") {
		t.Fatalf("renamed Min side: %d %s", response.StatusCode, body)
	}
	_, history := tracker.snapshot()
	if len(history) != 1 || history[0].Viewer != "Mor" || history[0].ViewerID != liv.ID {
		t.Fatalf("history after rename = %+v", history)
	}
	if viewer, ok := viewers.lookup(liv.Token); !ok || viewer.ID != liv.ID || viewer.Name != "Mor" {
		t.Fatalf("lookup after rename = %+v, %v", viewer, ok)
	}
	if saved := list.items[liv.ID]; len(saved) != 1 || saved[0].Title != "Rasmus Klump" {
		t.Fatalf("Min liste after rename = %+v", list.items)
	}
}

func TestViewerProfileSwitchChangesManifestImmediately(t *testing.T) {
	viewers := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	mor, err := viewers.add("Mor", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	unge, err := viewers.add("Unge", "teen", nil)
	if err != nil {
		t.Fatal(err)
	}
	barn, err := viewers.add("Barn", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newViewerLinksServer(t, viewers, nil, newTeenKidsAddon(t))

	_, body := get(t, server.URL+"/"+mor.Token+"/manifest.json")
	if !strings.Contains(body, `"id":"`+addonID+`"`) || strings.Contains(body, kidsAddonID) {
		t.Fatalf("Voksen manifest: %s", body)
	}
	_, body = get(t, server.URL+"/"+unge.Token+"/manifest.json")
	if !strings.Contains(body, `"id":"`+kidsAddonID+`"`) {
		t.Fatalf("Unge manifest id: %s", body)
	}
	if ids := manifestCatalogIDs(t, body); !strings.Contains(ids, "unge-film-popular") || !strings.Contains(ids, "unge-serier-search") {
		t.Fatalf("Unge manifest catalogs = %s", ids)
	}
	_, body = get(t, server.URL+"/"+barn.Token+"/manifest.json")
	if !strings.Contains(body, `"id":"`+kidsAddonID+`"`) {
		t.Fatalf("Børn manifest id: %s", body)
	}
	if ids := manifestCatalogIDs(t, body); ids != "kids-movies-popular,kids-movies-popular,kids-movies-search" {
		t.Fatalf("Børn manifest catalogs = %s", ids)
	}

	if _, err := viewers.update("Unge", nil, nil, nil, nil, ptr("kids"), nil); err != nil {
		t.Fatal(err)
	}
	_, body = get(t, server.URL+"/"+unge.Token+"/manifest.json")
	if ids := manifestCatalogIDs(t, body); ids != "kids-movies-popular,kids-movies-popular,kids-movies-search" {
		t.Fatalf("Unge -> Børn manifest catalogs = %s", ids)
	}
	if _, err := viewers.update("Unge", nil, nil, nil, nil, ptr("teen"), nil); err != nil {
		t.Fatal(err)
	}
	_, body = get(t, server.URL+"/"+unge.Token+"/manifest.json")
	if ids := manifestCatalogIDs(t, body); !strings.Contains(ids, "unge-film-popular") || !strings.Contains(ids, "unge-serier-search") {
		t.Fatalf("Børn -> Unge manifest catalogs = %s", ids)
	}
}
