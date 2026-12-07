package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// addonID is the manifest id; Nuvio collection sources reference catalogs
// by it. The kids addon has its own id so both can be installed side by side.
const (
	addonID     = "community.media-manager.private"
	kidsAddonID = "community.media-manager.kids"
)

const (
	nuvioCollectionID     = "media-manager-libraries"
	nuvioKidsCollectionID = "media-manager-kids"
)

func (a *addon) manifestID() string {
	if a.cfg.KidsMode {
		return kidsAddonID
	}
	return addonID
}

// Nuvio's "Collections" import format (NuvioTV CollectionsDataStore,
// NuvioMobile CollectionJsonPreserver). Importing from a URL replaces a
// collection with the same id, so re-importing updates it in place.
type nuvioCollection struct {
	ID               string        `json:"id"`
	Title            string        `json:"title"`
	PinToTop         bool          `json:"pinToTop"`
	FocusGlowEnabled bool          `json:"focusGlowEnabled"`
	ViewMode         string        `json:"viewMode"`
	ShowAllTab       bool          `json:"showAllTab"`
	Folders          []nuvioFolder `json:"folders"`
}
type nuvioFolder struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	CoverImageURL   string        `json:"coverImageUrl,omitempty"`
	CoverEmoji      string        `json:"coverEmoji,omitempty"`
	TileShape       string        `json:"tileShape"`
	HideTitle       bool          `json:"hideTitle"`
	HeroBackdropURL string        `json:"heroBackdropUrl,omitempty"`
	TitleLogoURL    string        `json:"titleLogoUrl,omitempty"`
	Sources         []nuvioSource `json:"sources"`
}
type nuvioSource struct {
	Provider  string `json:"provider"`
	AddonID   string `json:"addonId"`
	Type      string `json:"type"`
	CatalogID string `json:"catalogId"`
}

// collections serves one Nuvio collection, "Biblioteker", with a tile per
// library. Opening a tile shows the library's rows as tabs, like a Plex
// library, so only the few home rows need to be on Nuvio's front page.
func (a *addon) collections(w http.ResponseWriter, r *http.Request) {
	a.collectionsMu.Lock()
	cached, until := a.collectionsCache, a.collectionsUntil
	a.collectionsMu.Unlock()
	if cached == nil || time.Now().After(until) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		collections := []nuvioCollection{a.buildCollection(ctx)}
		if wrestling, ok := a.wrestlingCollection(ctx); ok {
			collections = append(collections, wrestling)
		}
		cancel()
		a.applyArt(collections)
		raw, err := json.Marshal(collections)
		if err != nil {
			http.Error(w, "collection unavailable", http.StatusInternalServerError)
			return
		}
		cached = raw
		a.collectionsMu.Lock()
		a.collectionsCache, a.collectionsUntil = raw, time.Now().Add(12*time.Hour)
		a.collectionsMu.Unlock()
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(cached)
}

func (a *addon) collectionsFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="nuvio-collections.json"`)
	a.collections(w, r)
}

func (a *addon) buildCollection(ctx context.Context) nuvioCollection {
	collection := nuvioCollection{ID: nuvioCollectionID, Title: "Biblioteker", PinToTop: true, FocusGlowEnabled: true, ViewMode: "TABBED_GRID", Folders: []nuvioFolder{}}
	if a.cfg.KidsMode {
		collection.ID, collection.Title = nuvioKidsCollectionID, "Børn"
	}
	for _, library := range a.catalogs.Libraries() {
		folder := nuvioFolder{ID: "mm-" + library.ID, Title: library.Name, TileShape: "LANDSCAPE", Sources: []nuvioSource{}}
		for _, row := range library.Rows {
			if a.currentSnapshot() != nil && !a.currentSnapshot().Has(row) && !a.episodeRowServed(row) {
				continue
			}
			// The row's shelf type, as the manifest lists it (catalogs.go).
			folder.Sources = append(folder.Sources, nuvioSource{Provider: "addon", AddonID: a.manifestID(), Type: library.Name, CatalogID: row})
		}
		if len(folder.Sources) == 0 {
			continue
		}
		folder.CoverImageURL = a.libraryBackdrop(ctx, library)
		folder.HeroBackdropURL = folder.CoverImageURL
		if folder.CoverImageURL == "" {
			folder.CoverEmoji = libraryEmoji(library)
		}
		collection.Folders = append(collection.Folders, folder)
	}
	return collection
}

// libraryBackdrop uses the backdrop of a title from the library's first rows,
// so each tile looks like the library it opens.
func (a *addon) libraryBackdrop(ctx context.Context, library catalogLibraryInfo) string {
	if a.currentSnapshot() == nil || a.tmdb == nil {
		return ""
	}
	tried := 0
	for _, row := range library.Rows {
		for _, item := range a.currentSnapshot().Catalogs[row] {
			if tried >= 6 || ctx.Err() != nil {
				return ""
			}
			tried++
			if backdrop, err := a.tmdb.Backdrop(ctx, library.Type, item.ID); err == nil && backdrop != "" {
				return backdrop
			}
		}
	}
	return ""
}

func libraryEmoji(library catalogLibraryInfo) string {
	name := strings.ToLower(library.Name)
	switch {
	case strings.Contains(name, "jul"):
		return "🎄"
	case strings.Contains(name, "tegnefilm"):
		return "🎨"
	case strings.Contains(name, "børn"):
		return "🧸"
	case library.Type == "series":
		return "📺"
	}
	return "🎬"
}
