package stremio

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

func bestRating(metadata *mediaMetadata) (float64, int, bool) {
	if metadata == nil || len(metadata.Ratings) == 0 {
		return 0, 0, false
	}
	// Prefer a direct IMDb rating, then TMDB, then Simkl's IMDb evidence.
	// Simkl evidence is useful but is explicitly not a direct IMDb response.
	for _, rating := range metadata.Ratings {
		if strings.EqualFold(rating.Source, "imdb") && rating.Value > 0 && !strings.Contains(strings.ToLower(rating.Provenance), "not a direct") {
			return rating.Value, rating.Votes, true
		}
	}
	for _, rating := range metadata.Ratings {
		if strings.EqualFold(rating.Source, "tmdb") && rating.Value > 0 {
			return rating.Value, rating.Votes, true
		}
	}
	for _, source := range []string{"imdb", "simkl"} {
		for _, rating := range metadata.Ratings {
			if strings.EqualFold(rating.Source, source) && rating.Value > 0 {
				return rating.Value, rating.Votes, true
			}
		}
	}
	for _, rating := range metadata.Ratings {
		if rating.Value > 0 {
			return rating.Value, rating.Votes, true
		}
	}
	return 0, 0, false
}
func metaRuntime(minutes int) string {
	if minutes <= 0 {
		return ""
	}
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%dh %02dmin", minutes/60, minutes%60)
}
func sortCatalog(items []mediaItem, order string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch order {
		case "rating_desc":
			av, ac, aok := bestRating(a.Metadata)
			bv, bc, bok := bestRating(b.Metadata)
			if aok != bok {
				return aok
			}
			if aok && av != bv {
				return av > bv
			}
			if aok && ac != bc {
				return ac > bc
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "votes_desc", "most_voted":
			_, ac, aok := bestRating(a.Metadata)
			_, bc, bok := bestRating(b.Metadata)
			if aok != bok {
				return aok
			}
			if ac != bc {
				return ac > bc
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "year_asc", "year_desc":
			if a.Year != b.Year {
				if order == "year_asc" {
					return a.Year < b.Year
				}
				return a.Year > b.Year
			}
			if order == "year_desc" {
				_, ac, aok := bestRating(a.Metadata)
				_, bc, bok := bestRating(b.Metadata)
				if aok != bok {
					return aok
				}
				if ac != bc {
					return ac > bc
				}
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "release_desc":
			if a.Metadata != nil && b.Metadata != nil && a.Metadata.ReleaseDate != b.Metadata.ReleaseDate {
				return a.Metadata.ReleaseDate > b.Metadata.ReleaseDate
			}
			if a.Year != b.Year {
				return a.Year > b.Year
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		case "title":
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		default: // created_desc
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.After(b.CreatedAt)
			}
			return strings.ToLower(a.Title) < strings.ToLower(b.Title)
		}
	})
}
func (a *addon) curatedCatalog(w http.ResponseWriter, r *http.Request, def catalogDefinition, extraRaw string) {
	extra, _ := url.ParseQuery(extraRaw)
	search := strings.ToLower(strings.TrimSpace(extra.Get("search")))
	skip, _ := strconv.Atoi(extra.Get("skip"))
	genre := strings.TrimSpace(extra.Get("genre"))
	library, err := a.mm.Library(r.Context())
	if err != nil {
		a.catalogRowFailure(w, r, def.ID, err)
		return
	}
	items := make([]mediaItem, 0, len(library.items))
	for _, item := range library.items {
		if item.Kind != def.Type || item.identity("imdb") == "" || !def.Filter.Matches(item) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(item.Title), search) {
			continue
		}
		if genre != "" && (item.Metadata == nil || !hasGenre(item.Metadata.Genres, genre)) {
			continue
		}
		items = append(items, item)
	}
	sortCatalog(items, def.Sort)
	limit := def.Limit
	if limit <= 0 {
		limit = 30
	}
	metas := make([]map[string]any, 0, limit)
	for index := max(skip, 0); index < len(items) && len(metas) < limit; index++ {
		metas = append(metas, metaPreview(items[index]))
	}
	writeJSON(w, http.StatusOK, 60, map[string]any{"metas": metas})
}

func catalogCounts(set *catalogSet, library *libraryIndex) (map[string]int, map[string][]string) {
	counts := map[string]int{}
	genres := map[string][]string{}
	if set == nil || library == nil {
		return counts, genres
	}
	for _, def := range set.defs {
		counter := &genreCounter{}
		for _, item := range library.items {
			if item.Kind == def.Type && item.identity("imdb") != "" && def.Filter.Matches(item) {
				counts[def.ID]++
				if item.Metadata != nil {
					counter.add(item.Metadata.Genres)
				}
			}
		}
		if !def.Search && def.Episodes == "" {
			// Episode rows list shows by air date and have no genre filter.
			genres[def.ID] = counter.options()
		}
	}
	return counts, genres
}
