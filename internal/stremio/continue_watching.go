package stremio

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	continueWatchingCatalogID = "mm-fortsaet"
	continueWatchingName      = "Fortsæt"
	// continueWatchingLimit keeps the row to one small screen of unfinished titles.
	continueWatchingLimit = 12
	// Unfinished means the resume position is between these shares of the
	// runtime: barely started titles and nearly finished titles are left out.
	continueWatchingMinPercent = 2
	continueWatchingMaxPercent = 95
)

// continueWatchingEntry is one unfinished title for this profile.
type continueWatchingEntry struct {
	imdb   string
	kind   string
	name   string
	year   int
	poster string
	at     time.Time
}

// continueWatchingEntries returns the profile's unfinished titles, newest
// playback first. It only reads the existing playback tracker history, which is
// persisted by the PostgreSQL streaming playback store.
func (a *addon) continueWatchingEntries(ctx context.Context) []continueWatchingEntry {
	if a.playback == nil {
		return nil
	}
	_, history := a.playback.snapshot()
	entries := continueWatchingEntriesFromSessions(history, a.cfg.KidsMode)
	if len(entries) == 0 {
		return nil
	}
	viewer := viewerFrom(ctx)
	hidden := a.teenOnlyForRequest(viewer)
	if !a.cfg.KidsMode && len(hidden) == 0 {
		return entries
	}
	filtered := entries[:0]
	for _, entry := range entries {
		if hidden[entry.imdb] || !a.kidsAllowed(target{Kind: entry.kind, IMDb: entry.imdb}) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

// continueWatchingEntriesFromSessions is the pure selector behind the Fortsæt
// row. kids selects the kids/teen household profile; everyone else is the main
// profile. Only unfinished titles played by that profile are returned.
func continueWatchingEntriesFromSessions(sessions []PlaybackSession, kids bool) []continueWatchingEntry {
	byKey := make(map[string]continueWatchingEntry, len(sessions))
	for _, session := range sessions {
		if !continueWatchingProfileAllowed(session, kids) {
			continue
		}
		if session.Kind != "movie" && session.Kind != "series" {
			continue
		}
		if !imdbIDPattern.MatchString(session.IMDb) {
			continue
		}
		if !continueWatchingInProgress(session) {
			continue
		}
		at := playbackSessionTime(session)
		key := session.Kind + "\x00" + session.IMDb
		entry := continueWatchingEntry{
			imdb: session.IMDb, kind: session.Kind,
			name: strings.TrimSpace(session.Title), year: session.Year,
			poster: session.Poster, at: at,
		}
		existing, ok := byKey[key]
		if !ok {
			byKey[key] = entry
			continue
		}
		if at.After(existing.at) {
			if entry.name == "" {
				entry.name = existing.name
			}
			if entry.year == 0 {
				entry.year = existing.year
			}
			if entry.poster == "" {
				entry.poster = existing.poster
			}
			byKey[key] = entry
			continue
		}
		changed := false
		if existing.name == "" && entry.name != "" {
			existing.name = entry.name
			changed = true
		}
		if existing.year == 0 && entry.year != 0 {
			existing.year = entry.year
			changed = true
		}
		if existing.poster == "" && entry.poster != "" {
			existing.poster = entry.poster
			changed = true
		}
		if changed {
			byKey[key] = existing
		}
	}
	entries := make([]continueWatchingEntry, 0, len(byKey))
	for _, entry := range byKey {
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].at.Equal(entries[j].at) {
			if entries[i].at.IsZero() || entries[j].at.IsZero() {
				return entries[j].at.IsZero()
			}
			return entries[i].at.After(entries[j].at)
		}
		if entries[i].imdb != entries[j].imdb {
			return entries[i].imdb < entries[j].imdb
		}
		return entries[i].kind < entries[j].kind
	})
	if len(entries) > continueWatchingLimit {
		entries = entries[:continueWatchingLimit]
	}
	return entries
}

func continueWatchingProfileAllowed(session PlaybackSession, kids bool) bool {
	profile := strings.ToLower(strings.TrimSpace(session.Profile))
	if kids {
		return profile == "kids" || profile == "teen"
	}
	return profile != "kids" && profile != "teen"
}

func continueWatchingInProgress(session PlaybackSession) bool {
	if session.SizeBytes <= 0 || session.PositionBytes <= 0 {
		return false
	}
	return session.PositionBytes*100 >= session.SizeBytes*continueWatchingMinPercent &&
		session.PositionBytes*100 <= session.SizeBytes*continueWatchingMaxPercent
}

// continueWatchingManifestRows declares the per-profile Fortsæt row only when
// this profile has at least one unfinished title.
func (a *addon) continueWatchingManifestRows(ctx context.Context) []map[string]any {
	entries := a.continueWatchingEntries(ctx)
	hasMovie, hasSeries := false, false
	for _, entry := range entries {
		switch entry.kind {
		case "movie":
			hasMovie = true
		case "series":
			hasSeries = true
		}
	}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	rows := []map[string]any{}
	if hasMovie {
		rows = append(rows, map[string]any{
			"type": "movie", "id": continueWatchingCatalogID, "name": continueWatchingName, "extra": extra,
		})
	}
	if hasSeries {
		rows = append(rows, map[string]any{
			"type": "series", "id": continueWatchingCatalogID, "name": continueWatchingName, "extra": extra,
		})
	}
	return rows
}

// continueWatchingCatalog serves the profile's unfinished titles, newest
// playback first, without any outbound metadata lookup.
func (a *addon) continueWatchingCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != continueWatchingCatalogID {
		return false
	}
	if kind != "movie" && kind != "series" {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := []map[string]any{}
	for _, entry := range a.continueWatchingEntries(r.Context()) {
		if entry.kind != kind {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= continueWatchingLimit {
			break
		}
		metas = append(metas, a.continueWatchingMeta(entry))
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
	return true
}

// continueWatchingMeta renders a row entry from the recorded play and the
// current snapshot only; it never triggers network enrichment.
func (a *addon) continueWatchingMeta(entry continueWatchingEntry) map[string]any {
	meta := map[string]any{"id": entry.imdb, "type": entry.kind, "name": entry.name}
	poster := entry.poster
	if snapshot := a.currentSnapshot(); snapshot != nil {
		if item, ok := snapshot.Lookup(entry.imdb); ok && (item.Type == "" || item.Type == entry.kind) {
			if item.Name != "" {
				meta["name"] = item.Name
			}
			if item.Poster != "" {
				poster = item.Poster
			}
			if item.Background != "" {
				meta["background"] = item.Background
			}
			if item.ReleaseInfo != "" {
				meta["releaseInfo"] = item.ReleaseInfo
			}
			if item.IMDbRating != nil {
				meta["imdbRating"] = fmt.Sprintf("%.1f", *item.IMDbRating)
			}
			if len(item.Genres) > 0 {
				if translated := translateDanishGenres(item.Genres); len(translated) > 0 {
					meta["genres"] = translated
				} else {
					meta["genres"] = item.Genres
				}
			}
			if item.Description != "" {
				meta["description"] = item.Description
			}
		}
	}
	if _, ok := meta["releaseInfo"]; !ok && entry.year > 0 {
		meta["releaseInfo"] = strconv.Itoa(entry.year)
	}
	if poster == "" {
		poster = "https://images.metahub.space/poster/medium/" + entry.imdb + "/img"
	}
	meta["poster"] = poster
	return meta
}
