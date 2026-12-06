package catalog

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
	"uuid"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// SearchCandidate is one title's names as the library search sees them: its
// title, original title and aliases.
type SearchCandidate struct {
	ID    uuid.UUID
	Title string
	Year  *uint16
	Names []string
}

// RankSearch returns up to limit titles matching query, the way the website's
// search field always matched: a name contains the query (case and accents
// ignored) or the year equals it. Titles with a name that starts with the
// query come first, then by title in Danish order.
func RankSearch(candidates []SearchCandidate, query string, limit int) []uuid.UUID {
	needle := foldTitle(strings.TrimSpace(query))
	if len([]rune(needle)) < 2 || limit < 1 {
		return nil
	}
	type hit struct {
		candidate SearchCandidate
		starts    bool
	}
	hits := []hit{}
	for _, candidate := range candidates {
		matched, starts := false, false
		for _, name := range append([]string{candidate.Title}, candidate.Names...) {
			folded := foldTitle(name)
			if strings.Contains(folded, needle) {
				matched = true
				if strings.HasPrefix(folded, needle) {
					starts = true
				}
			}
		}
		if !matched && candidate.Year != nil && strconv.Itoa(int(*candidate.Year)) == needle {
			matched = true
		}
		if matched {
			hits = append(hits, hit{candidate: candidate, starts: starts})
		}
	}
	danish := collate.New(language.Danish, collate.Loose, collate.Numeric)
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].starts != hits[j].starts {
			return hits[i].starts
		}
		return danish.CompareString(hits[i].candidate.Title, hits[j].candidate.Title) < 0
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	ids := make([]uuid.UUID, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.candidate.ID)
	}
	return ids
}

// foldTitle lowercases and removes accents ("Amélie" -> "amelie"); Danish
// letters such as æ, ø and å stay as they are.
func foldTitle(value string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(value))
	if err != nil {
		return strings.ToLower(value)
	}
	return folded
}
