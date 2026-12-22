package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg" // decode uploaded tile images
	_ "image/png"  // decode uploaded logos
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CollectionView is one Nuvio collection as the owner sees it in the
// collection editor.
type CollectionView struct {
	ID      string           `json:"id"`
	Title   string           `json:"title"`
	Folders []CollectionTile `json:"folders"`
}

// CollectionTile is one tile; Own* say whether the owner's art is used.
type CollectionTile struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Cover    string `json:"cover,omitempty"`
	Emoji    string `json:"emoji,omitempty"`
	Logo     string `json:"logo,omitempty"`
	Hero     string `json:"hero,omitempty"`
	OwnCover bool   `json:"own_cover"`
	OwnLogo  bool   `json:"own_logo"`
	Rows     int    `json:"rows"`
	// CoverAt and LogoAt are when the owner's pictures were saved.
	CoverAt time.Time `json:"-"`
	LogoAt  time.Time `json:"-"`
}

var (
	// ErrArtInvalid is an upload that is not a usable image of the right kind.
	ErrArtInvalid = errors.New("the picture must be a JPEG tile or a PNG logo of at most 4 MB and at least 320 pixels wide")
	// ErrTileMissing is an unknown tile id.
	ErrTileMissing = errors.New("no tile with that id")
)

// MaxArtBytes bounds one uploaded picture.
const MaxArtBytes = 4 << 20

// Collections returns the profile's collections as Nuvio gets them.
func (s *Server) Collections(ctx context.Context, profile string) ([]CollectionView, error) {
	a, err := s.profileByID(profile)
	if err != nil {
		return nil, err
	}
	raw, err := a.collectionsJSON(ctx)
	if err != nil {
		return nil, err
	}
	var collections []nuvioCollection
	if err := json.Unmarshal(raw, &collections); err != nil {
		return nil, err
	}
	views := make([]CollectionView, 0, len(collections))
	for _, collection := range collections {
		view := CollectionView{ID: collection.ID, Title: collection.Title, Folders: []CollectionTile{}}
		for _, folder := range collection.Folders {
			coverAt, logoAt := a.artTime(folder.ID+".jpg"), a.artTime(folder.ID+"-logo.png")
			view.Folders = append(view.Folders, CollectionTile{
				ID: folder.ID, Title: folder.Title, Cover: folder.CoverImageURL, Emoji: folder.CoverEmoji, Logo: folder.TitleLogoURL, Hero: folder.HeroBackdropURL,
				OwnCover: !coverAt.IsZero(), OwnLogo: !logoAt.IsZero(), Rows: len(folder.Sources), CoverAt: coverAt, LogoAt: logoAt,
			})
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *Server) profileByID(profile string) (*addon, error) {
	for _, a := range s.profiles {
		if a.profileID() == profile {
			if a.cfg.UsenetStateDir == "" {
				return nil, ErrCatalogDisabled
			}
			return a, nil
		}
	}
	return nil, ErrCatalogMissing
}

func (a *addon) tileExists(ctx context.Context, id string) bool {
	raw, err := a.collectionsJSON(ctx)
	if err != nil {
		return false
	}
	var collections []nuvioCollection
	if json.Unmarshal(raw, &collections) != nil {
		return false
	}
	for _, collection := range collections {
		for _, folder := range collection.Folders {
			if folder.ID == id {
				return true
			}
		}
	}
	return false
}

// TileArt is the file with the owner's own picture for a tile.
func (s *Server) TileArt(profile, tile, kind string) (string, error) {
	a, err := s.profileByID(profile)
	if err != nil {
		return "", err
	}
	name, ok := tileArtName(tile, kind)
	if !ok || !a.artExists(name) {
		return "", ErrTileMissing
	}
	return filepath.Join(a.artDir(), name), nil
}

// tileArtName is the file name of a tile's own "cover" or "logo".
func tileArtName(tile, kind string) (string, bool) {
	name := tile + ".jpg"
	if kind == "logo" {
		name = tile + "-logo.png"
	}
	return name, (kind == "cover" || kind == "logo") && artFileName.MatchString(name)
}

// SetTileArt saves the owner's picture for a tile: kind "cover" (JPEG, the
// tile itself) or "logo" (PNG with transparency, shown above the rows).
func (s *Server) SetTileArt(ctx context.Context, profile, tile, kind string, picture []byte) error {
	a, err := s.profileByID(profile)
	if err != nil {
		return err
	}
	if !artFileName.MatchString(tile+".jpg") || !a.tileExists(ctx, tile) {
		return ErrTileMissing
	}
	name, ok := tileArtName(tile, kind)
	if !ok {
		return ErrArtInvalid
	}
	format := "jpeg"
	if kind == "logo" {
		format = "png"
	}
	if len(picture) == 0 || len(picture) > MaxArtBytes {
		return ErrArtInvalid
	}
	config, decoded, err := image.DecodeConfig(bytes.NewReader(picture))
	if err != nil || decoded != format || config.Width < 320 || config.Width > 8000 || config.Height > 8000 {
		return ErrArtInvalid
	}
	if err := os.MkdirAll(a.artDir(), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(a.artDir(), name), picture, 0o644); err != nil {
		if !replacementCommitted(err) {
			return err
		}
		logf("collections: own %s saved for %s but %v", kind, tile, err)
	}
	a.forgetCollections()
	logf("collections: own %s saved for %s", kind, tile)
	return nil
}

// SetTileHero sets (or with "" removes) the backdrop Nuvio shows behind a
// focused tile. Only https addresses are allowed.
func (s *Server) SetTileHero(ctx context.Context, profile, tile, hero string) error {
	a, err := s.profileByID(profile)
	if err != nil {
		return err
	}
	if !a.tileExists(ctx, tile) {
		return ErrTileMissing
	}
	hero = strings.TrimSpace(hero)
	if hero != "" {
		parsed, err := url.Parse(hero)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || len(hero) > 1000 {
			return ErrArtInvalid
		}
	}
	manifest := a.loadArtManifest()
	entry := manifest[tile]
	entry.Hero = hero
	if hero == "" {
		delete(manifest, tile)
	} else {
		manifest[tile] = entry
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.artDir(), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(a.artDir(), "art.json"), raw, 0o644); err != nil {
		if !replacementCommitted(err) {
			return err
		}
		logf("collections: hero for %s saved but %v", tile, err)
	}
	a.forgetCollections()
	return nil
}

// RemoveTileArt removes the owner's cover or logo; the tile falls back to
// its automatic picture.
func (s *Server) RemoveTileArt(ctx context.Context, profile, tile, kind string) error {
	a, err := s.profileByID(profile)
	if err != nil {
		return err
	}
	name, ok := tileArtName(tile, kind)
	if !ok || !a.tileExists(ctx, tile) {
		return ErrTileMissing
	}
	if err := os.Remove(filepath.Join(a.artDir(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	a.forgetCollections()
	return nil
}
