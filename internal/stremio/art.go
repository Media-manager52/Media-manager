package stremio

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Collection art: designed tile images and title logos for the Nuvio
// collection tiles, rendered by scripts/collection-art into <state>/art.
// A folder gets <folder id>.jpg as its tile (with hideTitle so Nuvio doesn't
// repeat the title that is already drawn on the tile) and <folder id>-logo.png
// as the logo Nuvio shows above the rows when the tile is focused. art.json may
// name a hero backdrop per folder. Folders without files keep their plain artwork.
var artFileName = regexp.MustCompile(`^[a-z0-9-]+\.(jpg|png)$`)

type artEntry struct {
	Hero string `json:"hero"`
}

func (a *addon) artDir() string { return filepath.Join(a.cfg.UsenetStateDir, "art") }

func (a *addon) loadArtManifest() map[string]artEntry {
	manifest := map[string]artEntry{}
	if raw, err := os.ReadFile(filepath.Join(a.artDir(), "art.json")); err == nil {
		_ = json.Unmarshal(raw, &manifest)
	}
	return manifest
}

// hasCompleteArt reports whether local artwork already supplies both the tile
// cover and hero backdrop for folderID, so remote artwork lookups can be skipped.
func (a *addon) hasCompleteArt(folderID string, manifest map[string]artEntry) bool {
	return a.cfg.PublicBaseURL != "" && a.artExists(folderID+".jpg") && manifest[folderID].Hero != ""
}

func (a *addon) applyArt(collections []nuvioCollection) {
	a.applyArtWithManifest(collections, a.loadArtManifest())
}

func (a *addon) applyArtWithManifest(collections []nuvioCollection, manifest map[string]artEntry) {
	if a.cfg.PublicBaseURL == "" {
		return
	}
	for c := range collections {
		for f := range collections[c].Folders {
			folder := &collections[c].Folders[f]
			if a.artExists(folder.ID + ".jpg") {
				folder.CoverImageURL = a.baseURL() + "/art/" + folder.ID + ".jpg"
				folder.CoverEmoji = ""
				folder.HideTitle = true
			}
			if a.artExists(folder.ID + "-logo.png") {
				folder.TitleLogoURL = a.baseURL() + "/art/" + folder.ID + "-logo.png"
			}
			if hero := manifest[folder.ID].Hero; hero != "" {
				folder.HeroBackdropURL = hero
			}
		}
	}
}

func (a *addon) artExists(name string) bool { return !a.artTime(name).IsZero() }

// artTime is when the picture was saved; zero when there is none.
func (a *addon) artTime(name string) time.Time {
	info, err := os.Stat(filepath.Join(a.artDir(), name))
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}
	}
	return info.ModTime()
}

func (a *addon) artFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !artFileName.MatchString(name) || !a.artExists(name) {
		http.NotFound(w, r)
		return
	}
	// The URL stays the same when the art is re-rendered, so let clients
	// refresh it daily instead of keeping it forever.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, filepath.Join(a.artDir(), name))
}
