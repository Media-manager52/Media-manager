package stremio

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func editorServer(t *testing.T) (*Server, *addon) {
	t.Helper()
	mm, root := fixture(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "catalogs-kids.json")
	snapshotPath := filepath.Join(dir, "snapshot-kids.json")
	if err := os.WriteFile(configPath, []byte(`{"libraries":[{"id":"kids-movies","name":"Børnefilm","type":"movie","rows":[{"id":"kids-movies-popular","name":"Populære","home":true}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshotPath, []byte(`{"source":"test","catalogs":{"kids-movies-popular":[{"id":"tt0000001","type":"movie","name":"Rasmus Klump","releaseInfo":"2026"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mmServer := httptest.NewServer(mm.handler(t))
	t.Cleanup(mmServer.Close)
	cfg := config{KidsMode: true, AddonToken: testToken, PublicBaseURL: "https://kids.example.test", AltMountRoot: root, CatalogConfig: configPath, CatalogSnapshot: snapshotPath, UsenetStateDir: filepath.Join(dir, "state")}
	a := newAddon(cfg, newMediaManager(mmServer.URL, "owner-token", mmServer.Client()), cinemeta{})
	return &Server{profiles: []*addon{a}, ctx: context.Background()}, a
}

func picture(t *testing.T, kind string, width int) []byte {
	t.Helper()
	var out bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, width, width*9/16))
	var err error
	if kind == "png" {
		err = png.Encode(&out, img)
	} else {
		err = jpeg.Encode(&out, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestCollectionEditorSavesChecksAndRemovesArt(t *testing.T) {
	server, a := editorServer(t)
	ctx := context.Background()
	views, err := server.Collections(ctx, "kids")
	if err != nil || len(views) == 0 || len(views[0].Folders) != 1 || views[0].Folders[0].ID != "mm-kids-movies" || views[0].Folders[0].OwnCover {
		t.Fatalf("views = %+v, %v", views, err)
	}
	if err := server.SetTileArt(ctx, "kids", "mm-kids-movies", "cover", picture(t, "jpeg", 640)); err != nil {
		t.Fatal(err)
	}
	if err := server.SetTileArt(ctx, "kids", "mm-kids-movies", "logo", picture(t, "png", 400)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		tile, kind string
		body       []byte
		want       error
	}{
		{"mm-kids-movies", "cover", picture(t, "png", 640), ErrArtInvalid},  // PNG as cover
		{"mm-kids-movies", "cover", picture(t, "jpeg", 100), ErrArtInvalid}, // too small
		{"mm-kids-movies", "cover", []byte("not a picture"), ErrArtInvalid},
		{"mm-nope", "cover", picture(t, "jpeg", 640), ErrTileMissing},
		{"../evil", "cover", picture(t, "jpeg", 640), ErrTileMissing},
	} {
		if err := server.SetTileArt(ctx, "kids", bad.tile, bad.kind, bad.body); !errors.Is(err, bad.want) {
			t.Fatalf("%s/%s err = %v", bad.tile, bad.kind, err)
		}
	}
	if err := server.SetTileHero(ctx, "kids", "mm-kids-movies", "http://insecure.example/x.jpg"); !errors.Is(err, ErrArtInvalid) {
		t.Fatalf("http hero err = %v", err)
	}
	if err := server.SetTileHero(ctx, "kids", "mm-kids-movies", "https://image.tmdb.org/t/p/original/x.jpg"); err != nil {
		t.Fatal(err)
	}
	raw, err := a.collectionsJSON(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/art/mm-kids-movies.jpg", "/art/mm-kids-movies-logo.png", "https://image.tmdb.org/t/p/original/x.jpg", `"hideTitle":true`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("collections lack %q: %s", want, raw)
		}
	}
	views, _ = server.Collections(ctx, "kids")
	if !views[0].Folders[0].OwnCover || !views[0].Folders[0].OwnLogo {
		t.Fatalf("own art not reported: %+v", views[0].Folders[0])
	}
	for kind, want := range map[string]string{"cover": "mm-kids-movies.jpg", "logo": "mm-kids-movies-logo.png"} {
		if file, err := server.TileArt("kids", "mm-kids-movies", kind); err != nil || filepath.Base(file) != want {
			t.Fatalf("%s file = %q, %v", kind, file, err)
		}
	}
	for _, bad := range [][2]string{{"mm-kids-movies", "hero"}, {"mm-nope", "cover"}, {"../art/mm-kids-movies", "cover"}} {
		if file, err := server.TileArt("kids", bad[0], bad[1]); !errors.Is(err, ErrTileMissing) {
			t.Fatalf("%v file = %q, %v", bad, file, err)
		}
	}
	if err := server.RemoveTileArt(ctx, "kids", "mm-kids-movies", "poster"); !errors.Is(err, ErrTileMissing) || !a.artExists("mm-kids-movies.jpg") {
		t.Fatalf("an unknown kind removed the cover: %v", err)
	}
	if err := server.RemoveTileArt(ctx, "kids", "mm-kids-movies", "cover"); err != nil {
		t.Fatal(err)
	}
	if err := server.SetTileHero(ctx, "kids", "mm-kids-movies", ""); err != nil {
		t.Fatal(err)
	}
	raw, _ = a.collectionsJSON(ctx)
	if strings.Contains(string(raw), "/art/mm-kids-movies.jpg") || strings.Contains(string(raw), "image.tmdb.org/t/p/original/x.jpg") {
		t.Fatalf("removed art still used: %s", raw)
	}
}
