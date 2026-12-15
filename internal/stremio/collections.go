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
	nuvioCollectionID          = "media-manager-libraries"
	nuvioStreamingCollectionID = "media-manager-streaming"
	nuvioKidsCollectionID      = "media-manager-kids"
	nuvioKidsHubsCollectionID  = "media-manager-kids-hubs"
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
	cached, err := a.collectionsJSON(r.Context())
	if err != nil {
		http.Error(w, "collection unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(cached)
}

// forgetCollections makes the next request build the collections again, for
// example after the owner changed a tile's art.
func (a *addon) forgetCollections() {
	a.collectionsMu.Lock()
	a.collectionsCache = nil
	a.collectionsMu.Unlock()
}

// collectionsJSON is the profile's Nuvio collections, cached for 12 hours.
func (a *addon) collectionsJSON(parent context.Context) ([]byte, error) {
	a.collectionsMu.Lock()
	cached, until := a.collectionsCache, a.collectionsUntil
	a.collectionsMu.Unlock()
	if cached == nil || time.Now().After(until) {
		ctx, cancel := context.WithTimeout(parent, 20*time.Second)
		art := a.loadArtManifest()
		collections := []nuvioCollection{a.buildCollection(ctx, art)}
		if streaming, ok := a.streamingCollection(); ok {
			collections = append(collections, streaming)
		}
		if kidsHubs, ok := a.kidsHubsCollection(); ok {
			collections = append(collections, kidsHubs)
		}
		if wrestling, ok := a.wrestlingCollectionWithArt(ctx, art); ok {
			collections = append(collections, wrestling)
		}
		cancel()
		a.applyArtWithManifest(collections, art)
		raw, err := json.Marshal(collections)
		if err != nil {
			return nil, err
		}
		cached = raw
		a.collectionsMu.Lock()
		a.collectionsCache, a.collectionsUntil = raw, time.Now().Add(12*time.Hour)
		a.collectionsMu.Unlock()
	}
	return cached, nil
}

func (a *addon) collectionsFile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Disposition", `attachment; filename="nuvio-collections.json"`)
	a.collections(w, r)
}

func (a *addon) buildCollection(ctx context.Context, art map[string]artEntry) nuvioCollection {
	collection := nuvioCollection{ID: nuvioCollectionID, Title: "Biblioteker", PinToTop: true, FocusGlowEnabled: true, ViewMode: "TABBED_GRID", Folders: []nuvioFolder{}}
	if a.cfg.KidsMode {
		collection.ID, collection.Title = nuvioKidsCollectionID, "Børn"
	}
	for _, library := range a.cat().Libraries() {
		folder := nuvioFolder{ID: "mm-" + library.ID, Title: library.Name, TileShape: "LANDSCAPE", Sources: []nuvioSource{}}
		for _, row := range library.Rows {
			if a.currentSnapshot() != nil && !a.currentSnapshot().Has(row) && !a.episodeRowServed(row) && !a.familyPopularRowServed(row) {
				continue
			}
			// The row's shelf type, as the manifest lists it (catalogs.go).
			folder.Sources = append(folder.Sources, nuvioSource{Provider: "addon", AddonID: a.manifestID(), Type: library.Name, CatalogID: row})
		}
		if len(folder.Sources) == 0 {
			continue
		}
		if !a.hasCompleteArt(folder.ID, art) {
			folder.CoverImageURL = a.libraryBackdrop(ctx, library)
			folder.HeroBackdropURL = folder.CoverImageURL
			if folder.CoverImageURL == "" {
				folder.CoverEmoji = libraryEmoji(library)
			}
		}
		collection.Folders = append(collection.Folders, folder)
	}
	return collection
}

type streamingHubSpec struct {
	id    string
	title string
	rows  []string
}

var streamingHubs = []streamingHubSpec{
	{id: "mm-hub-dr", title: "DR", rows: []string{"streaming-nyt-pa-drtv", "streaming-dr"}},
	{id: "mm-hub-tv2", title: "TV 2", rows: []string{"streaming-nyt-pa-tv-2-play", "streaming-tv-2"}},
	{id: "mm-hub-netflix", title: "Netflix", rows: []string{"streaming-nyt-pa-netflix", "streaming-netflix", "studier-netflix"}},
	{id: "mm-hub-disney", title: "Disney+", rows: []string{"streaming-nyt-pa-disney", "streaming-disney", "studier-disney", "studier-pixar", "studier-marvel", "studier-lucasfilm"}},
	{id: "mm-hub-hbo-max", title: "HBO Max", rows: []string{"streaming-nyt-pa-hbo-max", "streaming-hbo-max", "studier-warner-bros"}},
	{id: "mm-hub-apple-tv", title: "Apple TV+", rows: []string{"streaming-apple-tv", "studier-apple"}},
	{id: "mm-hub-prime", title: "Prime Video", rows: []string{"streaming-prime-video", "studier-amazon"}},
	{id: "mm-hub-viaplay", title: "Viaplay", rows: []string{"streaming-nyt-pa-viaplay", "streaming-viaplay"}},
	{id: "mm-hub-paramount", title: "Paramount+", rows: []string{"streaming-paramount"}},
	{id: "mm-hub-bbc", title: "BBC", rows: []string{"streaming-bbc"}},
}

// streamingCollection groups the major streaming services and Nordic channels
// into one dedicated hub row on the adult Nuvio home screen. Each tile opens
// that platform's new releases, series and films as tabs.
func (a *addon) streamingCollection() (nuvioCollection, bool) {
	if a.cfg.KidsMode || a.cat() == nil {
		return nuvioCollection{}, false
	}
	return a.hubCollection(nuvioStreamingCollectionID, "Streaming", streamingHubs)
}

var kidsHubs = []streamingHubSpec{
	{id: "mm-kidshub-ramasjang", title: "DR Ramasjang", rows: []string{"kids-kanaler-ramasjang"}},
	{id: "mm-kidshub-disney", title: "Disney", rows: []string{"kids-studier-disney", "kids-kanaler-disney-plus", "kids-kanaler-disney-junior", "kids-kanaler-disney-channel"}},
	{id: "mm-kidshub-pixar", title: "Pixar", rows: []string{"kids-studier-pixar"}},
	{id: "mm-kidshub-dreamworks", title: "DreamWorks", rows: []string{"kids-studier-dreamworks"}},
	{id: "mm-kidshub-illumination", title: "Illumination", rows: []string{"kids-studier-illumination"}},
	{id: "mm-kidshub-ghibli", title: "Studio Ghibli", rows: []string{"kids-studier-ghibli"}},
	{id: "mm-kidshub-nickelodeon", title: "Nickelodeon", rows: []string{"kids-kanaler-nickelodeon"}},
	{id: "mm-kidshub-cartoon-network", title: "Cartoon Network", rows: []string{"kids-kanaler-cartoon-network"}},
	{id: "mm-kidshub-dr-ultra", title: "DR Ultra", rows: []string{"unge-serier-dr-ultra"}},
}

// kidsHubsCollection groups the kids channels and animation studios into a
// visual logo hub row on the kids Nuvio home screen. On the /uden-unge
// variant, teenFilter automatically strips teen-only hubs such as DR Ultra.
func (a *addon) kidsHubsCollection() (nuvioCollection, bool) {
	if !a.cfg.KidsMode || a.cat() == nil {
		return nuvioCollection{}, false
	}
	return a.hubCollection(nuvioKidsHubsCollectionID, "Kanaler & Studier", kidsHubs)
}

func (a *addon) hubCollection(id, title string, specs []streamingHubSpec) (nuvioCollection, bool) {
	collection := nuvioCollection{ID: id, Title: title, PinToTop: false, FocusGlowEnabled: true, ViewMode: "TABBED_GRID", Folders: []nuvioFolder{}}
	snap := a.currentSnapshot()
	for _, hub := range specs {
		folder := nuvioFolder{ID: hub.id, Title: hub.title, TileShape: "LANDSCAPE", Sources: []nuvioSource{}}
		seenTabs := map[string]bool{}
		for _, rowID := range hub.rows {
			def, ok := a.cat().byID[rowID]
			if !ok {
				continue
			}
			if snap != nil && !snap.Has(rowID) && !a.episodeRowServed(rowID) {
				continue
			}
			tabKey := strings.ToLower(hubTabLabel(def))
			if tabKey != "" && seenTabs[tabKey] {
				continue
			}
			if tabKey != "" {
				seenTabs[tabKey] = true
			}
			kind := def.Shelf
			if kind == "" {
				kind = def.Type
			}
			folder.Sources = append(folder.Sources, nuvioSource{Provider: "addon", AddonID: a.manifestID(), Type: kind, CatalogID: rowID})
		}
		if len(folder.Sources) == 0 {
			continue
		}
		if a.cfg.PublicBaseURL == "" || !a.artExists(folder.ID+".jpg") {
			folder.CoverEmoji = "📺"
		}
		collection.Folders = append(collection.Folders, folder)
	}
	return collection, len(collection.Folders) > 0
}

func hubTabLabel(def catalogDefinition) string {
	if s := strings.TrimSpace(def.ShortName); s != "" {
		return s
	}
	return strings.TrimSpace(def.Name)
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
