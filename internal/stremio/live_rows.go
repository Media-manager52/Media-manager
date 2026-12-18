package stremio

import (
	"context"
	"net/http"
	"time"
)

const (
	readyMoviesCatalogID         = "ready-movies"
	readySeriesCatalogID         = "ready-series"
	familyPopularMoviesCatalogID = "family-popular-movies"
	familyPopularSeriesCatalogID = "family-popular-series"
	readyCandidatesTTL           = 30 * time.Second
)

type readyCacheEntry struct {
	snap               *catalogSnapshot
	kids               bool
	premeasuredVersion uint64
	premeasuredLen     int
	packsLen           int
	list               []readyCandidate
	until              time.Time
}

type premeasuredSnapshotItem struct {
	imdb string
	film premeasuredFilm
}

// isSeriesRelease reports whether a release name belongs to a TV episode or
// season pack rather than a feature film.
func isSeriesRelease(title string) bool {
	return isSeasonPack(title) || episodeTag.MatchString(title) || namedEpisodeTag.MatchString(title)
}

func premeasuredKind(imdb string, film premeasuredFilm, snap *catalogSnapshot) string {
	if film.Pack != nil {
		return "series"
	}
	if snap != nil {
		if item, ok := snap.Lookup(imdb); ok && (item.Type == "movie" || item.Type == "series") {
			return item.Type
		}
	}
	if isSeriesRelease(film.Release) {
		return "series"
	}
	return "movie"
}

func (a *addon) snapshotPremeasured() (items []premeasuredSnapshotItem, version uint64, packs []savedPack) {
	if a.usenet == nil {
		return nil, 0, nil
	}
	a.usenet.premeasured.mu.Lock()
	version = a.usenet.premeasured.version
	items = make([]premeasuredSnapshotItem, 0, len(a.usenet.premeasured.films))
	for imdb, film := range a.usenet.premeasured.films {
		if film.Release == "" || film.Path == "" {
			continue
		}
		items = append(items, premeasuredSnapshotItem{imdb: imdb, film: film})
	}
	a.usenet.premeasured.mu.Unlock()

	a.usenet.mu.Lock()
	packs = append([]savedPack(nil), a.usenet.history.Packs...)
	a.usenet.mu.Unlock()
	return items, version, packs
}

// liveManifestRows declares dynamic, always-current rows driven by what is
// already instant-ready on the server and what the household watches most.
// Each row is listed only when it actually has titles to show.
func (a *addon) liveManifestRows(ctx context.Context) []map[string]any {
	if a.usenet == nil || a.currentSnapshot() == nil {
		return nil
	}
	extra := []map[string]any{
		{"name": "skip", "isRequired": false},
		{"name": "genre", "isRequired": false},
	}
	rows := []map[string]any{}
	if a.hasReadyCandidate(ctx, "movie") {
		rows = append(rows, map[string]any{"type": "movie", "id": readyMoviesCatalogID, "name": "Klar med det samme · Film", "showInHome": false, "extra": extra})
	}
	if a.hasReadyCandidate(ctx, "series") {
		rows = append(rows, map[string]any{"type": "series", "id": readySeriesCatalogID, "name": "Klar med det samme · Serier", "showInHome": false, "extra": extra})
	}
	if !a.cfg.KidsMode {
		if len(a.familyPopularRanked("movie")) > 0 {
			rows = append(rows, map[string]any{"type": "movie", "id": familyPopularMoviesCatalogID, "name": "Populært i familien · Film", "showInHome": false, "extra": extra})
		}
		if len(a.familyPopularRanked("series")) > 0 {
			rows = append(rows, map[string]any{"type": "series", "id": familyPopularSeriesCatalogID, "name": "Populært i familien · Serier", "showInHome": false, "extra": extra})
		}
	}
	return rows
}

func (a *addon) liveCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	switch {
	case kind == "movie" && catalogID == readyMoviesCatalogID:
		a.serveReadyCatalog(w, r, "movie", extraRaw)
		return true
	case kind == "series" && catalogID == readySeriesCatalogID:
		a.serveReadyCatalog(w, r, "series", extraRaw)
		return true
	case !a.cfg.KidsMode && kind == "movie" && catalogID == familyPopularMoviesCatalogID:
		a.serveFamilyPopularCatalog(w, r, "movie", extraRaw)
		return true
	case !a.cfg.KidsMode && kind == "series" && catalogID == familyPopularSeriesCatalogID:
		a.serveFamilyPopularCatalog(w, r, "series", extraRaw)
		return true
	default:
		return false
	}
}
