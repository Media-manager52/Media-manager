package acquisition

import (
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

const maxSearchTitles = 8

// Use only names already attached to this catalog item. An alias changes the
// title evidence, never the verified IDs, year, episode scope or output policy.
func danishTaggedSeriesRelease(releaseTitle string, media catalog.MediaItem) bool {
	for _, title := range media.SavedTitles() {
		if releases.DanishTaggedSeriesRelease(releaseTitle, title) {
			return true
		}
	}
	return false
}

func mediaTitleMatches(releaseTitle string, media catalog.MediaItem) bool {
	for _, title := range media.SavedTitles() {
		if media.Kind == catalog.KindMovie && media.Year != nil && releases.MovieTitleMatches(releaseTitle, title, *media.Year) {
			return true
		}
		if releases.TitleMatches(releaseTitle, title) {
			return true
		}
	}
	return false
}

// One title per scheduled scan, not a burst of extra requests. Original and
// canonical names come first, followed by Danish aliases, then other aliases.
// CompleteSearches is durable; deferred/replayed work keeps the same query.
func searchTitle(search postgres.SearchContext) string {
	titles := searchTitles(search)
	if len(titles) == 0 {
		return ""
	}
	phase := search.CompleteSearches
	if search.EpisodeNumbering.Year != 0 {
		phase /= 2
	}
	return titles[phase%uint64(len(titles))]
}

// searchTitles are the saved names written for searching, in rotation order.
func searchTitles(search postgres.SearchContext) []string {
	titles := make([]string, 0, maxSearchTitles)
	seen := map[string]bool{}
	addQuery := func(query string) {
		key := strings.ToLower(query)
		if key != "" && !seen[key] && len(titles) < maxSearchTitles {
			seen[key] = true
			titles = append(titles, query)
		}
	}
	add := func(title string) { addQuery(releases.SearchQueryTitle(title)) }
	if search.Media.Metadata != nil {
		add(search.Media.Metadata.OriginalTitle)
	}
	add(search.Media.Title)
	if search.Media.Metadata != nil {
		for _, danish := range []bool{true, false} {
			for _, alias := range search.Media.Metadata.Aliases {
				language := strings.ToLower(strings.TrimSpace(alias.Language))
				isDanish := language == "da" || language == "dan" || language == "dk"
				if strings.TrimSpace(alias.Source) != "" && danish == isDanish {
					add(alias.Name)
				}
			}
		}
		addQuery(releases.FoldedSearchQueryTitle(search.Media.Metadata.OriginalTitle))
	}
	addQuery(releases.FoldedSearchQueryTitle(search.Media.Title))
	return titles
}

// foldedSearchTitle returns the single-letter folded query for the primary
// title when it differs from the scene digraph query (for example
// "Søndergaard" -> "Sondergaard" vs "Soendergaard").
func foldedSearchTitle(search postgres.SearchContext) (string, bool) {
	raw := search.Media.Title
	if search.Media.Metadata != nil && strings.TrimSpace(search.Media.Metadata.OriginalTitle) != "" {
		raw = search.Media.Metadata.OriginalTitle
	}
	digraph := releases.SearchQueryTitle(raw)
	folded := releases.FoldedSearchQueryTitle(raw)
	if folded == "" || strings.EqualFold(folded, digraph) {
		return "", false
	}
	return folded, true
}
