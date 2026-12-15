package stremio

import (
	"slices"
	"sort"
	"strings"
)

// Nuvio's Discover screen has a Genre picker per catalog, filled from the
// catalog's "genre" extra. The addon offers the genres a row really has, in
// Danish, so the picker reads the same on every TV whatever the app
// language is (Nuvio shows a genre it does not know as it is).

// genreLabels maps a stored genre (TMDB's English names, plus the Danish
// names some metadata carries) to its Danish picker labels. TMDB's combined
// TV genres count for both halves.
var genreLabels = map[string][]string{
	"action":             {"Action"},
	"adventure":          {"Eventyr"},
	"eventyr":            {"Eventyr"},
	"action & adventure": {"Action", "Eventyr"},
	"animation":          {"Animation"},
	"comedy":             {"Komedie"},
	"komedie":            {"Komedie"},
	"crime":              {"Krimi"},
	"krimi":              {"Krimi"},
	"kriminalitet":       {"Krimi"},
	"documentary":        {"Dokumentar"},
	"dokumentar":         {"Dokumentar"},
	"drama":              {"Drama"},
	"family":             {"Familie"},
	"familie":            {"Familie"},
	"fantasy":            {"Fantasy"},
	"science fiction":    {"Science fiction"},
	"science-fiction":    {"Science fiction"},
	"sci-fi":             {"Science fiction"},
	"sci-fi & fantasy":   {"Science fiction", "Fantasy"},
	"history":            {"Historie"},
	"historie":           {"Historie"},
	"horror":             {"Gyser"},
	"gyser":              {"Gyser"},
	"music":              {"Musik"},
	"musik":              {"Musik"},
	"mystery":            {"Mysterier"},
	"mysterium":          {"Mysterier"},
	"romance":            {"Romantik"},
	"romantik":           {"Romantik"},
	"thriller":           {"Thriller"},
	"tv movie":           {"TV-film"},
	"tv-film":            {"TV-film"},
	"war":                {"Krig"},
	"krig":               {"Krig"},
	"war & politics":     {"Krig og politik"},
	"krig og politik":    {"Krig og politik"},
	"western":            {"Western"},
	"kids":               {"Børn"},
	"children":           {"Børn"},
	"børn":               {"Børn"},
	"reality":            {"Reality"},
	"talk":               {"Talkshow"},
	"news":               {"Nyheder"},
	"soap":               {"Sæbeopera"},
}

// genreMinTitles is how many titles of a row a genre needs to be offered;
// a genre with one title would mostly lead to a near-empty page.
const genreMinTitles = 2

// itemGenreLabels returns the Danish labels of a title's genres, each once.
// A genre without a Danish label keeps its own name.
func itemGenreLabels(genres []string) []string {
	out := []string{}
	for _, genre := range genres {
		trimmed := strings.TrimSpace(genre)
		if trimmed == "" {
			continue
		}
		labels, ok := lookupGenreLabels(trimmed)
		if !ok {
			if !slices.Contains(out, trimmed) {
				out = append(out, trimmed)
			}
			continue
		}
		for _, label := range labels {
			if !slices.Contains(out, label) {
				out = append(out, label)
			}
		}
	}
	return out
}

// lookupGenreLabels finds the labels of a stored genre. ASCII names use a
// stack buffer so filtering a row does not allocate for every title.
func lookupGenreLabels(genre string) ([]string, bool) {
	if len(genre) <= 64 {
		var buf [64]byte
		for i := 0; i < len(genre); i++ {
			c := genre[i]
			if c >= 0x80 {
				labels, ok := genreLabels[strings.ToLower(genre)]
				return labels, ok
			}
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf[i] = c
		}
		labels, ok := genreLabels[string(buf[:len(genre)])]
		return labels, ok
	}
	labels, ok := genreLabels[strings.ToLower(genre)]
	return labels, ok
}

// hasGenre reports whether a title's genres include the picked label. The
// comparison ignores case, so an older client sending TMDB's English name
// ("Horror") still finds the titles.
func hasGenre(genres []string, picked string) bool {
	picked = strings.TrimSpace(picked)
	if picked == "" {
		return true
	}
	// The picked name is read like a stored one, so "Comedy", "Komedie"
	// and "komedie" all mean Komedie.
	wanted, wantedKnown := lookupGenreLabels(picked)
	matchLabel := func(label string) bool {
		return genreLabelMatch(label, picked, wanted, wantedKnown)
	}
	for _, genre := range genres {
		trimmed := strings.TrimSpace(genre)
		if trimmed == "" {
			continue
		}
		if labels, ok := lookupGenreLabels(trimmed); ok {
			for _, label := range labels {
				if matchLabel(label) {
					return true
				}
			}
			continue
		}
		if matchLabel(trimmed) {
			return true
		}
	}
	for _, genre := range genres {
		if strings.EqualFold(strings.TrimSpace(genre), picked) {
			return true
		}
	}
	return false
}

func genreLabelMatch(label, picked string, wanted []string, wantedKnown bool) bool {
	if !wantedKnown {
		return strings.EqualFold(label, picked)
	}
	for _, want := range wanted {
		if strings.EqualFold(label, want) {
			return true
		}
	}
	return false
}

// genreMinRowTitles is the smallest row that gets a genre picker: a film
// series or a short list is scrolled through faster than filtered.
var genreMinRowTitles = 15

// genreCounter collects the genre labels of one row.
type genreCounter struct {
	titles int
	labels map[string]int
}

func (c *genreCounter) add(genres []string) {
	if c.labels == nil {
		c.labels = map[string]int{}
	}
	c.titles++
	for _, label := range itemGenreLabels(genres) {
		c.labels[label]++
	}
}

// options are the labels with enough titles in Danish alphabetical order,
// or nil for a short row or when fewer than two remain (a picker with one
// choice is noise).
func (c *genreCounter) options() []string {
	if c.titles < genreMinRowTitles {
		return nil
	}
	out := []string{}
	for label, count := range c.labels {
		if count >= genreMinTitles {
			out = append(out, label)
		}
	}
	if len(out) < 2 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return danishSortKey(out[i]) < danishSortKey(out[j]) })
	return out
}

// danishSortKey orders æ, ø and å after z, as Danish does ('{', '|' and
// '}' follow 'z' in ASCII).
var danishSortReplacer = strings.NewReplacer("æ", "{", "ø", "|", "å", "}")

func danishSortKey(value string) string {
	return danishSortReplacer.Replace(strings.ToLower(value))
}

// catalogExtras is the extra list of a browsable row: paging and, when the
// row has at least two genres, the genre picker.
func catalogExtras(genres []string) []map[string]any {
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	if len(genres) > 0 {
		extra = append(extra, map[string]any{"name": "genre", "isRequired": false, "options": genres})
	}
	return extra
}
