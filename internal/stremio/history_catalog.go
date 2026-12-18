package stremio

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
)

// historyCatalog exposes the local, owner-only playback history. It is not a
// provider catalog: it never calls Plex, Media Manager or an indexer.
func (a *addon) historyCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	if a.usenet == nil {
		http.NotFound(w, r)
		return
	}
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	entries := a.usenet.historyEntries(kind)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].PlayedAt.After(entries[j].PlayedAt) })
	seen := map[string]bool{}
	metas := make([]map[string]any, 0, catalogPageSize)
	for _, entry := range entries {
		if !a.kidsAllowed(target{Kind: entry.Kind, IMDb: entry.IMDb}) {
			continue
		}
		if seen[entry.IMDb] || (search != "" && !strings.Contains(strings.ToLower(entry.Title), search)) {
			continue
		}
		seen[entry.IMDb] = true
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= catalogPageSize {
			break
		}
		poster := "https://images.metahub.space/poster/medium/" + entry.IMDb + "/img"
		if event, ok := a.ufcEventByID(r.Context(), entry.IMDb); ok {
			meta, _ := a.ufcMeta(event, false)
			poster, _ = meta["poster"].(string)
		} else if show, ok := a.wrestlingEventByID(r.Context(), entry.IMDb); ok && show.Poster != "" {
			poster = show.Poster
		} else if fight, ok := a.boxingFightByID(entry.IMDb); ok {
			poster = firstNonEmpty(fight.Poster, boxingFallbackPoster)
		}
		releaseInfo := ""
		name := entry.Title
		if entry.Year > 0 {
			releaseInfo = strconv.Itoa(entry.Year)
		}
		description := entry.Release
		if entry.Kind == "series" {
			description = fmt.Sprintf("S%02dE%02d · %s", entry.Season, entry.Episode, entry.Release)
		}
		if item, ok := a.currentSnapshot().Lookup(entry.IMDb); ok {
			if item.Name != "" {
				name = item.Name
			}
			if item.Poster != "" {
				poster = item.Poster
			}
			if item.ReleaseInfo != "" {
				releaseInfo = item.ReleaseInfo
			}
		}
		meta := map[string]any{"id": entry.IMDb, "type": kind, "name": name, "poster": poster}
		if releaseInfo != "" {
			meta["releaseInfo"] = releaseInfo
		}
		if description != "" {
			meta["description"] = description
		}
		metas = append(metas, meta)
	}
	writeJSON(w, http.StatusOK, 0, map[string]any{"metas": metas})
}

// packRootOf returns the release folder (<category>/<release>) that holds a
// prepared file, so sibling episodes are only looked up inside the same pack.
func packRootOf(relative string) (string, bool) {
	parts := strings.Split(strings.Trim(path.Clean(relative), "/"), "/")
	// category, release folder and at least the file itself.
	if len(parts) < 3 || parts[0] == "." || parts[0] == ".." || parts[1] == ".." {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}
