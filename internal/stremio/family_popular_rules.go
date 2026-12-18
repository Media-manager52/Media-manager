package stremio

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type familyPopularTally struct {
	imdb    string
	name    string
	year    int
	plays   int
	viewers map[string]bool
	lastAt  time.Time
}

func (a *addon) serveFamilyPopularCatalog(w http.ResponseWriter, r *http.Request, kind, extraRaw string) {
	ranked := a.familyPopularRanked(kind)
	extra, _ := url.ParseQuery(extraRaw)
	genre := strings.TrimSpace(extra.Get("genre"))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas := make([]map[string]any, 0, catalogPageSize)
	for _, t := range ranked {
		meta, genres := a.liveMetaCard(kind, t.imdb, t.name, t.year, nil)
		if genre != "" && !hasGenre(genres, genre) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(metas) >= catalogPageSize {
			break
		}
		metas = append(metas, meta)
	}
	if extraRaw == "" {
		a.queueTitlePages(r.Context(), kind, metas)
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

func (a *addon) familyPopularRanked(kind string) []*familyPopularTally {
	counts := map[string]*familyPopularTally{}
	record := func(imdb, name, viewer string, year int, at time.Time) {
		if !imdbIDPattern.MatchString(imdb) {
			return
		}
		t := counts[imdb]
		if t == nil {
			t = &familyPopularTally{imdb: imdb, name: name, year: year, viewers: map[string]bool{}}
			counts[imdb] = t
		}
		t.plays++
		if viewer != "" {
			t.viewers[viewer] = true
		}
		if at.After(t.lastAt) {
			t.lastAt = at
			if name != "" {
				t.name = name
			}
			if year > 0 {
				t.year = year
			}
		}
	}

	if a.playback != nil {
		live, history := a.playback.snapshot()
		for _, s := range append(live, history...) {
			if s.Profile == "kids" || s.Kind != kind || s.IMDb == "" {
				continue
			}
			record(s.IMDb, s.Title, s.Viewer, s.Year, s.StartedAt)
		}
	}
	if a.usenet != nil {
		for _, entry := range a.usenet.historyEntries(kind) {
			record(entry.IMDb, entry.Title, "", entry.Year, entry.PlayedAt)
		}
	}

	ranked := make([]*familyPopularTally, 0, len(counts))
	for _, t := range counts {
		ranked = append(ranked, t)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		si := len(ranked[i].viewers)*3 + ranked[i].plays
		sj := len(ranked[j].viewers)*3 + ranked[j].plays
		if si != sj {
			return si > sj
		}
		if !ranked[i].lastAt.Equal(ranked[j].lastAt) {
			return ranked[i].lastAt.After(ranked[j].lastAt)
		}
		return ranked[i].imdb < ranked[j].imdb
	})
	return ranked
}

func (a *addon) liveMetaCard(kind, imdb, fallbackName string, fallbackYear int, media *mediaItem) (map[string]any, []string) {
	if snap := a.currentSnapshot(); snap != nil {
		if item, ok := snap.Lookup(imdb); ok {
			poster := item.Poster
			if poster == "" {
				poster = "https://images.metahub.space/poster/medium/" + imdb + "/img"
			}
			meta := map[string]any{
				"id":     imdb,
				"type":   kind,
				"name":   firstNonEmpty(item.Name, fallbackName, imdb),
				"poster": poster,
			}
			if item.Background != "" {
				meta["background"] = item.Background
			}
			if item.ReleaseInfo != "" {
				meta["releaseInfo"] = item.ReleaseInfo
			} else if fallbackYear > 0 {
				meta["releaseInfo"] = strconv.Itoa(fallbackYear)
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
			return meta, item.Genres
		}
	}
	if media != nil {
		meta := metaPreview(*media)
		var genres []string
		if media.Metadata != nil {
			genres = media.Metadata.Genres
			if translated := translateDanishGenres(genres); len(translated) > 0 {
				meta["genres"] = translated
			}
		}
		return meta, genres
	}
	meta := map[string]any{
		"id":     imdb,
		"type":   kind,
		"name":   firstNonEmpty(fallbackName, imdb),
		"poster": "https://images.metahub.space/poster/medium/" + imdb + "/img",
	}
	if fallbackYear > 0 {
		meta["releaseInfo"] = strconv.Itoa(fallbackYear)
	}
	return meta, nil
}
