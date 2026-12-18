package stremio

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// fights lists the fetched fights, newest first, and whether every day of
// the period has been fetched.
func (a *addon) boxingFights() ([]boxingFight, bool) {
	c := &a.boxing
	c.ensure()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	complete := c.pendingLocked(now) == ""
	if !complete {
		select {
		case c.nudged <- struct{}{}:
		default:
		}
	}
	oldest := now.UTC().AddDate(0, 0, -boxingDays).Format("2006-01-02")
	fights := []boxingFight{}
	for date, day := range c.days {
		if date < oldest {
			continue
		}
		fights = append(fights, day.Fights...)
	}
	sort.Slice(fights, func(i, j int) bool {
		if fights[i].Date != fights[j].Date {
			return fights[i].Date > fights[j].Date
		}
		return fights[i].ID > fights[j].ID
	})
	return fights, complete
}

func (a *addon) boxingFightByID(id string) (boxingFight, bool) {
	if !boxingIDPattern.MatchString(id) || !a.boxingEnabled() {
		return boxingFight{}, false
	}
	a.boxing.ensure()
	a.boxing.mu.Lock()
	defer a.boxing.mu.Unlock()
	for _, day := range a.boxing.days {
		for _, fight := range day.Fights {
			if fight.id() == id {
				return fight, true
			}
		}
	}
	return boxingFight{}, false
}

func (a *addon) boxingMeta(fight boxingFight, full bool) map[string]any {
	meta := map[string]any{"id": fight.id(), "type": "movie", "name": fight.Name, "poster": firstNonEmpty(fight.Poster, boxingFallbackPoster),
		"releaseInfo": fight.Date[:4], "released": fight.Date + "T00:00:00.000Z", "genres": []string{"Boksning"}}
	if fight.Background != "" {
		meta["background"] = fight.Background
	}
	if description := strings.TrimSpace(strings.TrimSpace(fight.Venue + "\n\n" + fight.Description)); description != "" {
		meta["description"] = description
	}
	if full {
		meta["behaviorHints"] = map[string]any{"defaultVideoId": fight.id()}
	}
	return meta
}

func boxingRowID() string { return "boxing-fights" }

// boxingShelf is the manifest type (Nuvio Discover Type) of the boxing row.
const boxingShelf = "Boksning"

func (a *addon) boxingManifestRows() []map[string]any {
	if !a.boxingEnabled() {
		return nil
	}
	return []map[string]any{{"type": boxingShelf, "id": boxingRowID(), "name": "Seneste kampe", "showInHome": false, "extra": []map[string]any{{"name": "skip", "isRequired": false}}}}
}

func (a *addon) boxingRow() ([]map[string]any, bool) {
	fights, complete := a.boxingFights()
	today := a.boxing.clock().UTC().Format("2006-01-02")
	metas := []map[string]any{}
	for _, fight := range fights {
		if len(metas) >= boxingRowLimit {
			break
		}
		if fight.Date > today || (a.boxing.check != nil && !fight.Checked.IsZero() && fight.Streams == 0) {
			continue // not fought yet, or nobody uploaded it
		}
		if a.boxing.check != nil && fight.Checked.IsZero() {
			complete = false
		}
		metas = append(metas, a.boxingMeta(fight, false))
	}
	return metas, complete
}

func (a *addon) boxingCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != boxingRowID() {
		return false
	}
	if !a.boxingEnabled() || (kind != "movie" && kind != boxingShelf) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, complete := a.boxingRow()
	if skip > 0 {
		metas = []map[string]any{}
	}
	maxAge := int(time.Hour.Seconds())
	if !complete {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"metas": metas})
	return true
}

func (a *addon) boxingMetaResponse(w http.ResponseWriter, id string) {
	fight, ok := a.boxingFightByID(id)
	if !ok {
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, int(time.Hour.Seconds()), map[string]any{"meta": a.boxingMeta(fight, true)})
}

// boxingFolder is the Boxing tile, with the newest fight's artwork as cover.
func (a *addon) boxingFolder() (nuvioFolder, bool) {
	if !a.boxingEnabled() {
		return nuvioFolder{}, false
	}
	folder := nuvioFolder{ID: "mm-boxing", Title: "Boksning", TileShape: "LANDSCAPE", CoverEmoji: "🥊", Sources: []nuvioSource{
		{Provider: "addon", AddonID: a.manifestID(), Type: boxingShelf, CatalogID: boxingRowID()},
	}}
	metas, _ := a.boxingRow()
	for _, meta := range metas {
		if background, _ := meta["background"].(string); background != "" {
			folder.CoverImageURL, folder.HeroBackdropURL, folder.CoverEmoji = background, background, ""
			break
		}
	}
	return folder, true
}

// boxingStreams asks Media Manager's stream search how many uploads a fight
// has. A search with a provider still loading counts only when it found
// something; one that is unavailable (often) does not hold the answer up.
func (a *addon) boxingStreams(ctx context.Context, fight boxingFight) (int, error) {
	year, _ := strconv.Atoi(fight.Date[:4])
	in := map[string]any{"kind": "movie", "event_id": boxingIDPrefix + fight.Date, "title": fight.Name, "year": year}
	var result usenetResults
	if err := a.mm.do(ctx, "POST", "/api/v1/streaming/search", in, &result); err != nil {
		return 0, err
	}
	if len(result.Releases) == 0 {
		for _, provider := range result.Providers {
			if provider.State == "deferred" {
				return 0, errors.New("a provider is still loading")
			}
		}
	}
	return len(result.Releases), nil
}
