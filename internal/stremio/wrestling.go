package stremio

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The Wrestling collection: one tile per promotion, each with its big events
// (TMDB lists PLEs and PPVs as movies) and its weekly shows (IMDb series).
// Rows are built live from TMDB and cached, so new events appear by
// themselves; Media Manager already finds both kinds on Usenet.

const (
	nuvioWrestlingCollectionID = "media-manager-wrestling"
	wrestlingRowTTL            = 6 * time.Hour
	wrestlingErrorTTL          = 15 * time.Minute
	wrestlingEventLimit        = 60
	// TMDB's discover index lags: on 2026-11-29 it missed WWE Crown Jewel
	// 2026 (Nov 7) while search found it, so both are asked.
	wrestlingDiscoverPages = 2
)

type wrestlingShow struct {
	IMDb string
	Name string
}

type wrestlingPromotion struct {
	ID      string
	Name    string
	Company int // TMDB production company
	// Queries are searched as "<query> <year>" for this and last year.
	Queries []string
	Prefix  *regexp.Regexp
	Weekly  []wrestlingShow
	// Wiki is Wikipedia's list of the promotion's events.
	Wiki string
}

var wrestlingPromotions = []wrestlingPromotion{
	{
		ID: "wwe", Name: "WWE", Company: 146598, Wiki: "List_of_WWE_pay-per-view_and_livestreaming_supercards",
		Queries: []string{"WWE", "NXT"},
		Prefix:  regexp.MustCompile(`(?i)^(?:WWE|NXT)\b`),
		Weekly: []wrestlingShow{
			{"tt0185103", "WWE Raw"},
			{"tt0227972", "WWE SmackDown"},
			{"tt1601141", "WWE NXT"},
		},
	},
	{
		ID: "aew", Name: "AEW", Company: 119828, Wiki: "List_of_All_Elite_Wrestling_pay-per-view_events",
		Queries: []string{"AEW"},
		Prefix:  regexp.MustCompile(`(?i)^AEW\b`),
		Weekly: []wrestlingShow{
			{"tt10691888", "AEW Dynamite"},
			{"tt27776045", "AEW Collision"},
		},
	},
}

// wrestlingSideShow marks TMDB entries that are not the event itself: pre and
// post shows, countdowns, AEW Buy-In/Zero Hour, press conferences.
var wrestlingSideShow = regexp.MustCompile(`(?i)\b(?:countdown|pre[ -]?show|post[ -]?show|kick[ -]?off|buy[ -]?in|zero hour|tailgate brawl|press conference|media day|weigh[ -]?ins?)\b`)

var wrestlingTitleNoise = regexp.MustCompile(`[^a-z0-9]+`)

// wrestlingEventKey folds TMDB's duplicate entries of one event together
// ("NXT Stand & Deliver 2026" and "WWE NXT Stand & Deliver 2026").
func wrestlingEventKey(title string) string {
	key := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(title)), "wwe ")
	return wrestlingTitleNoise.ReplaceAllString(key, "")
}

func wrestlingEventsRowID(p wrestlingPromotion) string { return "wrestling-" + p.ID + "-events" }
func wrestlingWeeklyRowID(p wrestlingPromotion) string { return "wrestling-" + p.ID + "-weekly" }

func (a *addon) wrestlingEnabled() bool { return a.tmdb != nil && !a.cfg.KidsMode }

func (a *addon) wrestlingManifestRows() []map[string]any {
	if !a.wrestlingEnabled() {
		return nil
	}
	rows := []map[string]any{}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	for _, p := range wrestlingPromotions {
		rows = append(rows,
			// Each promotion is its own shelf (Discover Type), so its two
			// rows keep the short names its Kampsport tile shows as tabs.
			map[string]any{"type": p.Name, "id": wrestlingEventsRowID(p), "name": "Store shows", "showInHome": false, "extra": extra},
			map[string]any{"type": p.Name, "id": wrestlingWeeklyRowID(p), "name": "Ugentlige shows", "showInHome": false, "extra": extra},
		)
	}
	return rows
}

func wrestlingRow(catalogID string) (wrestlingPromotion, string, bool) {
	for _, p := range wrestlingPromotions {
		switch catalogID {
		case wrestlingEventsRowID(p):
			return p, "movie", true
		case wrestlingWeeklyRowID(p):
			return p, "series", true
		}
	}
	return wrestlingPromotion{}, "", false
}

// wrestlingCatalog reports whether catalogID is a wrestling row and answers it.
func (a *addon) wrestlingCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	p, rowKind, ok := wrestlingRow(catalogID)
	if !ok {
		return false
	}
	if !a.wrestlingEnabled() || (kind != rowKind && kind != p.Name) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, err := a.wrestlingMetasWithError(r.Context(), p, rowKind)
	if skip > 0 {
		// Each row is one page; Nuvio asks for more only past its end.
		metas = nil
	}
	if metas == nil {
		metas = []map[string]any{}
	}
	maxAge := int(time.Hour.Seconds())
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
