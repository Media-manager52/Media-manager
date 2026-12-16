package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Min liste: titles a person saves on their own page (Min side). They appear
// as a personal row "Min liste" at the top of that person's own address.

// WatchItem is one saved title.
type WatchItem struct {
	IMDb, Kind, Title, Poster string
	Year                      int
	AddedAt                   time.Time
}

// WatchlistBackend stores the lists in PostgreSQL when wired.
type WatchlistBackend interface {
	Add(ctx context.Context, viewerID string, item WatchItem) error
	Remove(ctx context.Context, viewerID, imdb string) error
	List(ctx context.Context, viewerID string) ([]WatchItem, error)
	// ProfileTitles are the titles saved by the people of one addon profile,
	// most saved first.
	ProfileTitles(ctx context.Context, profile string, limit int) ([]WatchItem, error)
}

// premeasureFavoritesLimit bounds the saved titles a night run prepares first.
const premeasureFavoritesLimit = 60

// ErrWatchlistFull is returned when a list holds the most titles allowed.
var ErrWatchlistFull = errors.New("the list is full")

const watchlistCatalogID = "mm-min-liste"

// watchlistVisibleItems keeps the saved order and drops the titles this
// viewer's profile may not see (age filter and the Børn teen section).
func (a *addon) watchlistVisibleItems(viewer requestViewer, items []WatchItem) []WatchItem {
	hidden := a.teenOnlyForRequest(viewer)
	visible := make([]WatchItem, 0, len(items))
	for _, item := range items {
		if (item.Kind != "movie" && item.Kind != "series") || hidden[item.IMDb] || !a.kidsAllowed(target{IMDb: item.IMDb, Kind: item.Kind}) {
			continue
		}
		visible = append(visible, item)
	}
	return visible
}

// watchlistMeta renders a saved title with the same artwork and fallbacks as
// the other catalog rows, preferring current snapshot metadata.
func (a *addon) watchlistMeta(item WatchItem) map[string]any {
	meta := map[string]any{"id": item.IMDb, "type": item.Kind, "name": item.Title}
	poster := item.Poster
	if snap, ok := a.currentSnapshot().Lookup(item.IMDb); ok && (snap.Type == "" || snap.Type == item.Kind) {
		if snap.Name != "" {
			meta["name"] = snap.Name
		}
		if snap.Poster != "" {
			poster = snap.Poster
		}
		if snap.Background != "" {
			meta["background"] = snap.Background
		}
		if snap.ReleaseInfo != "" {
			meta["releaseInfo"] = snap.ReleaseInfo
		}
		if snap.IMDbRating != nil {
			meta["imdbRating"] = fmt.Sprintf("%.1f", *snap.IMDbRating)
		}
		if len(snap.Genres) > 0 {
			if translated := translateDanishGenres(snap.Genres); len(translated) > 0 {
				meta["genres"] = translated
			} else {
				meta["genres"] = snap.Genres
			}
		}
		if snap.Description != "" {
			meta["description"] = snap.Description
		}
	}
	if _, ok := meta["releaseInfo"]; !ok && item.Year > 0 {
		meta["releaseInfo"] = strconv.Itoa(item.Year)
	}
	if poster == "" {
		poster = "https://images.metahub.space/poster/medium/" + item.IMDb + "/img"
	}
	meta["poster"] = poster
	return meta
}

// watchlistManifestRows are the personal rows for a person with at least one
// visible saved title. An empty list shows no row at all.
func (a *addon) watchlistManifestRows(ctx context.Context) []map[string]any {
	rows, _ := a.watchlistManifestRowsResult(ctx)
	return rows
}

func (a *addon) watchlistManifestRowsResult(ctx context.Context) ([]map[string]any, error) {
	viewer := viewerFrom(ctx)
	if a.watchlist == nil || viewer.ID == "" {
		return nil, nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	items, err := a.watchlist.List(queryCtx, viewer.ID)
	cancel()
	if err != nil {
		return nil, err
	}
	if len(a.watchlistVisibleItems(viewer, items)) == 0 {
		return nil, nil
	}
	return []map[string]any{
		{"type": "movie", "id": watchlistCatalogID, "name": "Min liste"},
		{"type": "series", "id": watchlistCatalogID, "name": "Min liste"},
	}, nil
}

// watchlistCatalog serves the person's own list as a catalog row, in the same
// order as Min side and with the same poster fallbacks as other rows.
func (a *addon) watchlistCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID string) bool {
	if catalogID != watchlistCatalogID {
		return false
	}
	viewer := viewerFrom(r.Context())
	metas := []map[string]any{}
	if a.watchlist != nil && viewer.ID != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		items, err := a.watchlist.List(ctx, viewer.ID)
		cancel()
		if err != nil {
			a.catalogRowFailure(w, r, watchlistCatalogID, err)
			return true
		}
		for _, item := range a.watchlistVisibleItems(viewer, items) {
			if item.Kind != kind {
				continue
			}
			metas = append(metas, a.watchlistMeta(item))
		}
	}
	a.queueTitlePages(r.Context(), kind, metas)
	writeJSON(w, http.StatusOK, 0, map[string]any{"metas": metas})
	return true
}

// searchProfileTitles finds titles in the profile's own catalogs (so a kids
// profile only finds kids titles), best name match first.
func (a *addon) searchProfileTitles(query string, exclude map[string]bool, limit int) []catalogSnapshotItem {
	query = strings.ToLower(strings.TrimSpace(query))
	snapshot := a.currentSnapshot()
	if len([]rune(query)) < 2 || snapshot == nil {
		return nil
	}
	type hit struct {
		item  catalogSnapshotItem
		score int
	}
	seen := map[string]bool{}
	var hits []hit
	for _, items := range snapshot.Catalogs {
		for _, item := range items {
			if seen[item.ID] || exclude[item.ID] || !strings.HasPrefix(item.ID, "tt") {
				continue
			}
			name := strings.ToLower(item.Name)
			score := 0
			switch {
			case name == query:
				score = 3
			case strings.HasPrefix(name, query):
				score = 2
			case strings.Contains(name, query):
				score = 1
			}
			if score == 0 {
				continue
			}
			seen[item.ID] = true
			hits = append(hits, hit{item, score})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].item.Name < hits[j].item.Name
	})
	out := []catalogSnapshotItem{}
	for _, h := range hits {
		out = append(out, h.item)
		if len(out) == limit {
			break
		}
	}
	return out
}

// teenOnlyTitles is the set of titles a Børn person must not find or keep.
func (a *addon) teenOnlyTitles(viewer Viewer) map[string]bool {
	return a.teenOnlyForProfile(viewer.Profile)
}

func (a *addon) teenOnlyForProfile(profile string) map[string]bool {
	if profile != "kids" || !a.hasTeen() {
		return nil
	}
	_, _, only := newTeenFilter(a, nil).sets()
	return only
}

// teenOnlyForRequest applies the Børn teen-section filter while leaving the
// Unge profile's teen titles visible.
func (a *addon) teenOnlyForRequest(viewer requestViewer) map[string]bool {
	if viewer.ViewerProfile != "" && viewer.ViewerProfile != "kids" {
		return nil
	}
	if viewer.Profile != "kids" {
		return nil
	}
	return a.teenOnlyForProfile("kids")
}

// snapshotTitle finds a title in the profile's catalogs by IMDb id.
func (a *addon) snapshotTitle(imdb string) (catalogSnapshotItem, bool) {
	snapshot := a.currentSnapshot()
	if snapshot == nil || !strings.HasPrefix(imdb, "tt") {
		return catalogSnapshotItem{}, false
	}
	for _, items := range snapshot.Catalogs {
		for _, item := range items {
			if item.ID == imdb && (item.Type == "movie" || item.Type == "series") {
				return item, true
			}
		}
	}
	return catalogSnapshotItem{}, false
}

// premeasureFavorites are the saved titles of this profile's people that the
// profile's catalogs contain, most saved first.
func (a *addon) premeasureFavorites(snapshot *catalogSnapshot) []catalogSnapshotItem {
	if a.watchlist == nil || snapshot == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	saved, err := a.watchlist.ProfileTitles(ctx, a.profileID(), premeasureFavoritesLimit)
	if err != nil {
		logf("premeasure: saved titles: %v", err)
		return nil
	}
	var items []catalogSnapshotItem
	for _, title := range saved {
		if item, ok := a.snapshotTitle(title.IMDb); ok {
			items = append(items, item)
			continue
		}
		// A main-profile saved title is still the family's request when the
		// nightly catalog refresh no longer contains it. A child's profile
		// only prepares titles in its own snapshot, never anything else.
		if !a.cfg.KidsMode && (title.Kind == "movie" || title.Kind == "series") && imdbIDPattern.MatchString(title.IMDb) && strings.TrimSpace(title.Title) != "" {
			items = append(items, catalogSnapshotItem{ID: title.IMDb, Type: title.Kind, Name: title.Title})
		}
	}
	return items
}
