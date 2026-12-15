package stremio

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectionArtReplacesTileAndAddsLogo(t *testing.T) {
	state := t.TempDir()
	art := filepath.Join(state, "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"mm-danish-movies.jpg":      "jpeg",
		"mm-danish-movies-logo.png": "png",
		"art.json":                  `{"mm-danish-movies":{"hero":"https://image.tmdb.org/t/p/w1280/druk.jpg"}}`,
	} {
		if err := os.WriteFile(filepath.Join(art, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", UsenetStateDir: state}, nil, cinemeta{})
	collections := []nuvioCollection{{Folders: []nuvioFolder{
		{ID: "mm-danish-movies", CoverImageURL: "https://image.tmdb.org/old.jpg", HeroBackdropURL: "https://image.tmdb.org/old.jpg"},
		{ID: "mm-julefilm", CoverEmoji: "🎄"},
	}}}
	a.applyArt(collections)
	base := "https://stremio.example.test/" + testToken + "/art/"
	got := collections[0].Folders
	if got[0].CoverImageURL != base+"mm-danish-movies.jpg" || got[0].TitleLogoURL != base+"mm-danish-movies-logo.png" || got[0].HeroBackdropURL != "https://image.tmdb.org/t/p/w1280/druk.jpg" || !got[0].HideTitle {
		t.Fatalf("folder with art = %+v", got[0])
	}
	if got[1].CoverImageURL != "" || got[1].TitleLogoURL != "" || got[1].CoverEmoji != "🎄" || got[1].HideTitle {
		t.Fatalf("folder without art changed: %+v", got[1])
	}

	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	server := srv.URL
	response, body := get(t, server+"/"+testToken+"/art/mm-danish-movies.jpg")
	if response.StatusCode != 200 || body != "jpeg" || response.Header.Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("art file: %d %q %v", response.StatusCode, body, response.Header)
	}
	for _, bad := range []string{"art.json", "..%2Fsecret.jpg", "Mm.jpg", "missing.jpg"} {
		if response, _ := get(t, server+"/"+testToken+"/art/"+bad); response.StatusCode != 404 {
			t.Fatalf("%s: status %d", bad, response.StatusCode)
		}
	}
	if response, _ := get(t, server+"/wrong-token/art/mm-danish-movies.jpg"); response.StatusCode != 404 {
		t.Fatalf("wrong token: %d", response.StatusCode)
	}
}

func TestCollectionArtMissingBrokenAndOversizedFiles(t *testing.T) {
	state := t.TempDir()
	art := filepath.Join(state, "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	huge := append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{0x42}, 5<<20)...)
	corrupt := []byte("not an image")
	if err := os.WriteFile(filepath.Join(art, "mm-huge.jpg"), huge, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "mm-corrupt.jpg"), corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(art, "does-not-exist.jpg"), filepath.Join(art, "mm-broken.jpg")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(art, "mm-dir.jpg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "art.json"), []byte(`{"mm-broken":`), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://stremio.example.test", UsenetStateDir: state}, nil, cinemeta{})
	collections := []nuvioCollection{{Folders: []nuvioFolder{
		{ID: "mm-huge", CoverEmoji: "🎬", CoverImageURL: "https://image.tmdb.org/old.jpg"},
		{ID: "mm-corrupt", CoverEmoji: "🎬"},
		{ID: "mm-broken", CoverEmoji: "🎬"},
		{ID: "mm-dir", CoverEmoji: "🎬"},
		{ID: "mm-missing", CoverEmoji: "🎬"},
	}}}
	a.applyArt(collections)
	got := collections[0].Folders
	base := "https://stremio.example.test/" + testToken + "/art/"
	if got[0].CoverImageURL != base+"mm-huge.jpg" || got[0].CoverEmoji != "" || !got[0].HideTitle {
		t.Fatalf("oversized image tile=%+v", got[0])
	}
	if got[1].CoverImageURL != base+"mm-corrupt.jpg" || got[1].CoverEmoji != "" || !got[1].HideTitle {
		t.Fatalf("broken image tile=%+v", got[1])
	}
	for _, folder := range got[2:] {
		if folder.CoverImageURL != "" || folder.CoverEmoji != "🎬" || folder.HideTitle {
			t.Fatalf("missing/unusable art must fall back to default tile: %+v", folder)
		}
	}

	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	response, body := get(t, srv.URL+"/"+testToken+"/art/mm-huge.jpg")
	if response.StatusCode != http.StatusOK || len(body) != len(huge) {
		t.Fatalf("oversized art: status=%d len=%d want=%d", response.StatusCode, len(body), len(huge))
	}
	response, body = get(t, srv.URL+"/"+testToken+"/art/mm-corrupt.jpg")
	if response.StatusCode != http.StatusOK || body != string(corrupt) {
		t.Fatalf("broken art: status=%d body=%q", response.StatusCode, body)
	}
	for _, name := range []string{"mm-broken.jpg", "mm-dir.jpg", "mm-missing.jpg"} {
		if response, _ := get(t, srv.URL+"/"+testToken+"/art/"+name); response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", name, response.StatusCode)
		}
	}
}

func TestViewerTokenArtURLsNameViewerAndServeImage(t *testing.T) {
	_, _, kids := newKidsAddonWithService(t)
	kids.cfg.AddonToken = kidsTestToken
	state := t.TempDir()
	art := filepath.Join(state, "art")
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(art, "mm-kids-movies.jpg"), []byte("jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	kids.cfg.UsenetStateDir = state
	kids.forgetCollections()
	owner := newAddon(config{AddonToken: testToken, PublicBaseURL: "https://owner.example.test"}, nil, cinemeta{})
	store := newViewerStore(filepath.Join(t.TempDir(), "viewers.json"))
	viewer, err := store.add("Liv", "kids", nil)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := newProfileHandler(store, nil, owner, kids)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	response, body := get(t, server.URL+"/"+viewer.Token+"/collections.json")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("viewer collections: %d %s", response.StatusCode, body)
	}
	want := "https://kids.example.test/" + viewer.Token + "/art/mm-kids-movies.jpg"
	if !strings.Contains(body, want) || strings.Contains(body, kidsTestToken) || strings.Contains(body, testToken) {
		t.Fatalf("viewer art URL must name the viewer token: %s", body)
	}
	response, image := get(t, server.URL+"/"+viewer.Token+"/art/mm-kids-movies.jpg")
	if response.StatusCode != http.StatusOK || image != "jpeg" || response.Header.Get("Cache-Control") != "public, max-age=86400" {
		t.Fatalf("viewer art fetch: %d %q %v", response.StatusCode, image, response.Header)
	}
	if response, _ := get(t, server.URL+"/wrong-token/art/mm-kids-movies.jpg"); response.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong token art: %d", response.StatusCode)
	}
}
