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

// MatchesSearch reports whether query finds the candidate's title, original
// title, alias or exact year. Case, accents and punctuation are ignored, so
// "Spider Man" finds "Spider-Man" and a filename's words find its library
// title. Unlike RankSearch it accepts a one-character query and keeps the
// caller's own sort order.
func MatchesSearch(candidate SearchCandidate, query string) bool {
	needle := FoldTitle(strings.TrimSpace(query))
	if needle == "" {
		return false
	}
	matched, _ := matchCandidate(candidate, needle)
	return matched
}

// RankSearch returns up to limit titles matching query, the way the website's
// search field always matched: a name contains the query (case and accents
// ignored) or the year equals it. Titles with a name that starts with the
// query come first, then by title in Danish order.
func RankSearch(candidates []SearchCandidate, query string, limit int) []uuid.UUID {
	needle := FoldTitle(strings.TrimSpace(query))
	if len([]rune(needle)) < 2 || limit < 1 {
		return nil
	}
	type hit struct {
		candidate SearchCandidate
		starts    bool
	}
	hits := []hit{}
	for _, candidate := range candidates {
		matched, starts := matchCandidate(candidate, needle)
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

func matchCandidate(candidate SearchCandidate, needle string) (matched, starts bool) {
	for _, name := range append([]string{candidate.Title}, candidate.Names...) {
		folded := FoldTitle(name)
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
	return matched, starts
}

// FoldTitle lowercases, removes accents ("Amélie" -> "amelie") and turns
// punctuation and runs of whitespace into single spaces, so words are
// compared without their punctuation. Danish æ and ø stay as they are (å
// folds with the other accents). Search and exact title matching share it so
// both treat names alike.
func FoldTitle(value string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), strings.ToLower(value))
	if err != nil {
		folded = strings.ToLower(value)
	}
	var result strings.Builder
	result.Grow(len(folded))
	pendingSpace := false
	for _, letter := range folded {
		if unicode.IsLetter(letter) || unicode.IsDigit(letter) {
			if pendingSpace && result.Len() > 0 {
				result.WriteByte(' ')
			}
			result.WriteRune(letter)
			pendingSpace = false
			continue
		}
		pendingSpace = true
	}
	return result.String()
}
