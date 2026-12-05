package stremio

import (
	"net/http/httptest"
	"os"
	"path/filepath"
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
