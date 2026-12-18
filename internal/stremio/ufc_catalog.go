package stremio

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ufcDisplayName adds the Fight Night number TheSportsDB knows to
// Wikipedia's name: "UFC Fight Night 294: Procházka vs. Stirling".
func ufcDisplayName(event ufcEvent, art ufcArtwork) string {
	if m := ufcFightNightNo.FindStringSubmatch(art.Event); m != nil && ufcFightNightColon.MatchString(event.Name) {
		return "UFC Fight Night " + m[1] + ": " + ufcFightNightColon.ReplaceAllString(event.Name, "")
	}
	return event.Name
}

func (a *addon) ufcMeta(event ufcEvent, full bool) (map[string]any, bool) {
	art, known := a.ufc.artworkFor(event)
	meta := map[string]any{"id": event.id(), "type": "movie", "name": ufcDisplayName(event, art), "poster": firstNonEmpty(art.Poster, ufcFallbackPoster),
		"releaseInfo": strconv.Itoa(event.year()), "released": event.Date + "T00:00:00.000Z", "genres": []string{"UFC"}}
	if art.Background != "" {
		meta["background"] = art.Background
	}
	description := art.Description
	if art.Venue != "" {
		description = strings.TrimSpace(art.Venue + "\n\n" + description)
	}
	if description != "" {
		meta["description"] = description
	}
	if full {
		meta["behaviorHints"] = map[string]any{"defaultVideoId": event.id()}
	}
	return meta, known
}

func ufcBigEventsRowID() string  { return "ufc-events" }
func ufcFightNightRowID() string { return "ufc-fight-nights" }

// ufcShelf is the manifest type (Nuvio Discover Type) of the UFC rows.
const ufcShelf = "UFC"

func (a *addon) ufcManifestRows() []map[string]any {
	if !a.ufcEnabled() {
		return nil
	}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	return []map[string]any{
		{"type": ufcShelf, "id": ufcBigEventsRowID(), "name": "Store events", "showInHome": false, "extra": extra},
		{"type": ufcShelf, "id": ufcFightNightRowID(), "name": "Fight Nights", "showInHome": false, "extra": extra},
	}
}

// ufcRow lists a tab's aired cards, newest first. complete is false while
// some artwork is still being fetched.
func (a *addon) ufcRow(ctx context.Context, fightNights bool, now time.Time) ([]map[string]any, bool) {
	metas, complete, _ := a.ufcRowWithError(ctx, fightNights, now)
	return metas, complete
}

func (a *addon) ufcRowWithError(ctx context.Context, fightNights bool, now time.Time) ([]map[string]any, bool, error) {
	events, err := a.ufcEvents(ctx)
	today := ufcAiredToday(now)
	limit := ufcBigEventLimit
	if fightNights {
		limit = ufcFightNightLimit
	}
	metas := []map[string]any{}
	complete := true
	for _, event := range events {
		if len(metas) >= limit {
			break
		}
		if !event.aired(today) || event.fightNight() != fightNights {
			continue
		}
		meta, known := a.ufcMeta(event, false)
		complete = complete && known
		metas = append(metas, meta)
	}
	return metas, complete, err
}

func (a *addon) ufcCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != ufcBigEventsRowID() && catalogID != ufcFightNightRowID() {
		return false
	}
	if !a.ufcEnabled() || (kind != "movie" && kind != ufcShelf) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, complete, err := a.ufcRowWithError(r.Context(), catalogID == ufcFightNightRowID(), time.Now())
	if skip > 0 {
		metas = []map[string]any{} // each tab is one page
	}
	maxAge := int(time.Hour.Seconds())
	if !complete {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	if err != nil {
		if r.Context().Err() != nil {
			markInternalHeader(w, noStoreHeader)
			maxAge = 0
		} else if a.catalogRowDegraded(w, r, catalogID, err) {
			maxAge = rowFailureMaxAge
		}
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"metas": metas})
	return true
}

// ufcMetaResponse answers the meta resource for a ufc:<date> id.
func (a *addon) ufcMetaResponse(w http.ResponseWriter, r *http.Request, id string) {
	event, ok := a.ufcEventByID(r.Context(), id)
	if !ok || !a.ufcEnabled() {
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	meta, known := a.ufcMeta(event, true)
	maxAge := int(time.Hour.Seconds())
	if !known {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"meta": meta})
}

// ufcFolder is the UFC tile: big events (numbered cards and specials) and
// Fight Nights as tabs, with the newest card's artwork as its cover.
func (a *addon) ufcFolder(ctx context.Context) (nuvioFolder, bool) {
	return a.ufcFolderWithArt(ctx, a.loadArtManifest())
}

func (a *addon) ufcFolderWithArt(ctx context.Context, art map[string]artEntry) (nuvioFolder, bool) {
	if !a.ufcEnabled() {
		return nuvioFolder{}, false
	}
	folder := nuvioFolder{ID: "mm-ufc", Title: "UFC", TileShape: "LANDSCAPE", CoverEmoji: "🥊", Sources: []nuvioSource{
		{Provider: "addon", AddonID: a.manifestID(), Type: ufcShelf, CatalogID: ufcBigEventsRowID()},
		{Provider: "addon", AddonID: a.manifestID(), Type: ufcShelf, CatalogID: ufcFightNightRowID()},
	}}
	if a.hasCompleteArt(folder.ID, art) {
		return folder, true
	}
	events, _ := a.ufcEvents(ctx)
	today := ufcAiredToday(time.Now())
	for _, event := range events {
		if event.aired(today) && !event.fightNight() {
			a.ufc.artworkNow(ctx, event) // the collection is cached for hours
			break
		}
	}
	metas, _ := a.ufcRow(ctx, false, time.Now())
	for _, meta := range metas {
		if background, _ := meta["background"].(string); background != "" {
			folder.CoverImageURL, folder.HeroBackdropURL, folder.CoverEmoji = background, background, ""
			break
		}
	}
	return folder, true
}
