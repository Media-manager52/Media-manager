package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// portalWatchlist returns the person's list and, for a search, matching
// titles from their own profile's catalogs.
func portalWatchlist(ctx context.Context, profile *addon, viewer Viewer, query string) (list, results []portalTitle) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	items, _ := profile.watchlist.List(ctx, viewer.ID)
	hidden := profile.teenOnlyTitles(viewer)
	saved := map[string]bool{}
	for _, item := range items {
		if hidden[item.IMDb] || !profile.kidsAllowed(target{IMDb: item.IMDb, Kind: item.Kind}) {
			continue
		}
		saved[item.IMDb] = true
		year := ""
		if item.Year > 0 {
			year = fmt.Sprint(item.Year)
		}
		list = append(list, portalTitle{IMDb: item.IMDb, Title: item.Title, Detail: titleDetail(item.Kind, year), Poster: item.Poster, Saved: true})
	}
	if query != "" {
		for _, item := range profile.searchProfileTitles(query, profile.teenOnlyTitles(viewer), 12) {
			results = append(results, portalTitle{IMDb: item.ID, Title: item.Name, Detail: titleDetail(item.Type, item.ReleaseInfo), Poster: item.Poster, Saved: saved[item.ID]})
		}
	}
	return list, results
}

// portalWatchlistChange adds or removes a title. Only titles in the person's
// own profile's catalogs can be added, and a title that is not on the
// person's own list is not found (404), so another person's list is never
// touched and its absence is reported plainly.
func portalWatchlistChange(r *http.Request, profile *addon, viewer Viewer) (saved, failed string, status int) {
	if profile.watchlist == nil || viewer.ID == "" {
		return "", "Det kan ikke lade sig gøre lige nu.", 0
	}
	imdb := r.PostFormValue("imdb")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.PostFormValue("action") == "watch_remove" {
		items, err := profile.watchlist.List(ctx, viewer.ID)
		if err != nil {
			return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
		}
		onList := false
		for _, item := range items {
			if item.IMDb == imdb {
				onList = true
				break
			}
		}
		if !onList {
			return "", "Titlen står ikke på din liste.", http.StatusNotFound
		}
		if err := profile.watchlist.Remove(ctx, viewer.ID, imdb); err != nil {
			return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
		}
		return "Fjernet fra Min liste.", "", 0
	}
	item, ok := profile.snapshotTitle(imdb)
	if !ok || profile.teenOnlyTitles(viewer)[imdb] || !profile.kidsAllowed(target{Kind: item.Type, IMDb: item.ID}) {
		return "", "Den titel kan ikke gemmes her.", 0
	}
	year, _ := strconv.Atoi(strings.TrimSpace(item.ReleaseInfo))
	switch err := profile.watchlist.Add(ctx, viewer.ID, WatchItem{IMDb: item.ID, Kind: item.Type, Title: item.Name, Poster: item.Poster, Year: year}); {
	case errors.Is(err, ErrWatchlistFull):
		return "", "Listen er fuld. Fjern noget først.", 0
	case err != nil:
		return "", "Det kunne ikke gemmes lige nu. Prøv igen om lidt.", 0
	}
	return item.Name + " er gemt på Min liste.", "", 0
}
