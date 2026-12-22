package stremio

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"
)

const (
	readyForYouCatalogID = "mm-klar-til-dig"
	readyForYouName      = "Klar til dig"
	// readyForYouLimit keeps the row to one small screen of instant choices.
	readyForYouLimit = 12
)

// readyForYouEntry is one title with a prepared, measured file for this
// profile, with the time its readiness evidence was recorded.
type readyForYouEntry struct {
	imdb        string
	kind        string
	name        string
	year        int
	at          time.Time
	audio       []string
	subtitles   []string
	danishAudio bool
	languageSet bool
}

// readyForYouManifestRows declares the per-profile "Klar til dig" row only
// when the profile has at least one ready title. It reads existing premeasured
// state and never searches an indexer or TMDB.
func (a *addon) readyForYouManifestRows(ctx context.Context) []map[string]any {
	entries := a.readyForYouEntries(ctx)
	hasMovie, hasSeries := false, false
	for _, entry := range entries {
		switch entry.kind {
		case "movie":
			hasMovie = true
		case "series":
			hasSeries = true
		}
	}
	rows := []map[string]any{}
	if hasMovie {
		rows = append(rows, map[string]any{
			"type": "movie", "id": readyForYouCatalogID, "name": readyForYouName, "showInHome": false,
			"extra": []map[string]any{{"name": "skip", "isRequired": false}},
		})
	}
	if hasSeries {
		rows = append(rows, map[string]any{
			"type": "series", "id": readyForYouCatalogID, "name": readyForYouName, "showInHome": false,
			"extra": []map[string]any{{"name": "skip", "isRequired": false}},
		})
	}
	return rows
}

// readyForYouCatalog serves the profile's ready titles, newest evidence first.
func (a *addon) readyForYouCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != readyForYouCatalogID {
		return false
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := []map[string]any{}
	for _, entry := range a.readyForYouEntries(r.Context()) {
		if entry.kind != kind {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= readyForYouLimit {
			break
		}
		meta, _ := a.liveMetaCard(kind, entry.imdb, entry.name, entry.year, nil)
		metas = append(metas, meta)
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
	return true
}

// readyForYouEntries collects titles with a prepared, measured file this
// profile may play, newest readiness evidence first. Only in-memory state and
// the prepared file's presence on the mount are read.
func (a *addon) readyForYouEntries(ctx context.Context) []readyForYouEntry {
	if a.usenet == nil {
		return nil
	}
	viewer := viewerFrom(ctx)
	hidden := a.teenOnlyForRequest(viewer)
	kids := a.cfg.KidsMode

	var entries []readyForYouEntry
	add := func(entry readyForYouEntry) {
		if !imdbIDPattern.MatchString(entry.imdb) || (entry.kind != "movie" && entry.kind != "series") {
			return
		}
		if hidden[entry.imdb] || !a.kidsAllowed(target{Kind: entry.kind, IMDb: entry.imdb}) {
			return
		}
		if !readyForYouLanguageAllowed(kids, entry) {
			return
		}
		entries = append(entries, entry)
	}

	a.usenet.premeasured.mu.Lock()
	films := make(map[string]premeasuredFilm, len(a.usenet.premeasured.films))
	for imdb, film := range a.usenet.premeasured.films {
		films[imdb] = film
	}
	a.usenet.premeasured.mu.Unlock()

	a.usenet.mu.Lock()
	packs := append([]savedPack(nil), a.usenet.history.Packs...)
	choices := make([]choiceInfo, 0, len(a.usenet.choices))
	for _, info := range a.usenet.choices {
		if info.measured {
			choices = append(choices, info)
		}
	}
	a.usenet.mu.Unlock()

	snapshot := a.currentSnapshot()
	for imdb, film := range films {
		if film.Release == "" || film.Path == "" || !imdbIDPattern.MatchString(imdb) {
			continue
		}
		kind := premeasuredKind(imdb, film, snapshot)
		if kind != "movie" && kind != "series" {
			continue
		}
		if !a.usenet.offeredPrepared(target{Kind: kind, IMDb: imdb}, film.Release, film.Path) {
			continue
		}
		entry := readyForYouEntry{imdb: imdb, kind: kind, at: film.CoveredAt}
		if film.Pack != nil {
			entry.name, entry.year = film.Pack.Title, film.Pack.Year
			entry.audio, entry.subtitles = film.Pack.AudioLanguages, film.Pack.SubtitleLanguages
			entry.danishAudio = film.Pack.DanishAudio
			entry.languageSet = len(entry.audio) > 0 || len(entry.subtitles) > 0 || film.Pack.DanishAudio
		}
		if !entry.languageSet {
			name := normalizeReleaseTitle(film.Release)
			for _, info := range choices {
				if normalizeReleaseTitle(info.title) != name {
					continue
				}
				entry.audio, entry.subtitles = info.audio, info.subtitles
				entry.danishAudio = info.danishAudio
				entry.languageSet = true
				break
			}
		}
		add(entry)
	}

	for _, pack := range packs {
		if pack.Path == "" || !imdbIDPattern.MatchString(pack.IMDb) || !pack.Measured {
			continue
		}
		if pack.MeasuredPath != "" && !measuredUpload(pack.MeasuredPath, pack.Path, true) {
			continue
		}
		kind := pack.Kind
		if kind != "movie" && kind != "series" {
			if snapshot != nil {
				if item, ok := snapshot.Lookup(pack.IMDb); ok && (item.Type == "movie" || item.Type == "series") {
					kind = item.Type
				}
			}
			if kind != "movie" && kind != "series" {
				kind = "series"
			}
		}
		if !a.usenet.offeredPrepared(target{Kind: kind, IMDb: pack.IMDb}, pack.Release, pack.Path) {
			continue
		}
		add(readyForYouEntry{
			imdb: pack.IMDb, kind: kind, name: pack.Title, year: pack.Year, at: pack.PreparedAt,
			audio: pack.AudioLanguages, subtitles: pack.SubtitleLanguages, danishAudio: pack.DanishAudio,
			languageSet: len(pack.AudioLanguages) > 0 || len(pack.SubtitleLanguages) > 0 || pack.DanishAudio,
		})
	}

	// Drop stale entries? No: the prepared file check above already keeps only
	// files still on the mount. Deduplicate by title, keeping newest evidence.
	byKey := map[string]readyForYouEntry{}
	for _, entry := range entries {
		key := entry.kind + "\x00" + entry.imdb
		existing, ok := byKey[key]
		if !ok || entry.at.After(existing.at) {
			byKey[key] = entry
		}
	}
	out := make([]readyForYouEntry, 0, len(byKey))
	for _, entry := range byKey {
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].at.Equal(out[j].at) {
			// A missing timestamp is older than any recorded evidence.
			if out[i].at.IsZero() || out[j].at.IsZero() {
				return out[j].at.IsZero()
			}
			return out[i].at.After(out[j].at)
		}
		if out[i].imdb != out[j].imdb {
			return out[i].imdb < out[j].imdb
		}
		return out[i].kind < out[j].kind
	})
	return out
}

// readyForYouLanguageAllowed applies the profile's language preference: the
// kids profile needs measured Danish speech; the main profile accepts any
// measured, playable file. A premeasured kids film without a recorded track
// list is trusted because pre-measuring only remembers measured Danish files.
func readyForYouLanguageAllowed(kids bool, entry readyForYouEntry) bool {
	if !kids {
		return true
	}
	if entry.danishAudio || hasDanish(entry.audio) {
		return true
	}
	return !entry.languageSet
}
