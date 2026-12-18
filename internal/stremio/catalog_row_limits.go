package stremio

import (
	"fmt"
	"strings"
)

func catalogRowAgeLimit(filters ...catalogFilter) (int, bool) {
	limit := -1
	for _, filter := range filters {
		if value, ok := filterMaxAge(filter); ok && (limit < 0 || value < limit) {
			limit = value
		}
	}
	return limit, limit >= 0
}

// filterMaxAge returns the highest age a title passing this filter may have.
// Every branch in All must pass, so the strictest child wins; one branch in
// Any is enough, so the most lenient child wins (and an unbounded branch
// removes the limit). Not excludes titles and never lowers the maximum.
func filterMaxAge(filter catalogFilter) (int, bool) {
	limit := -1
	take := func(value int) {
		if value >= 0 && (limit < 0 || value < limit) {
			limit = value
		}
	}
	if filter.MaxAge != nil {
		take(*filter.MaxAge)
	}
	for _, child := range filter.All {
		if value, ok := filterMaxAge(child); ok {
			take(value)
		}
	}
	if len(filter.Any) > 0 {
		anyLimit := -1
		bounded := true
		for _, child := range filter.Any {
			value, ok := filterMaxAge(child)
			if !ok {
				bounded = false
				break
			}
			if anyLimit < 0 || value > anyLimit {
				anyLimit = value
			}
		}
		if bounded && anyLimit >= 0 {
			take(anyLimit)
		}
	}
	return limit, limit >= 0
}

func limitCatalogRowItems(items []catalogSnapshotItem, limit int) []catalogSnapshotItem {
	if limit <= 0 {
		limit = catalogDefaultRowLimit
	}
	if len(items) > limit {
		return items[:limit]
	}
	return items
}

func catalogItemIDSet(items []catalogSnapshotItem) map[string]bool {
	ids := make(map[string]bool, len(items))
	for _, item := range items {
		if id := strings.TrimSpace(item.ID); id != "" {
			ids[id] = true
		}
	}
	return ids
}

func catalogItemTitle(item catalogSnapshotItem) string {
	if name := strings.TrimSpace(item.Name); name != "" {
		return name
	}
	return strings.TrimSpace(item.ID)
}

func isTalkOrSoap(item catalogSnapshotItem) bool {
	for _, genre := range item.Genres {
		switch strings.ToLower(strings.TrimSpace(genre)) {
		case "talk", "talk-show", "talk show", "talkshow", "soap", "soap opera", "sæbeopera":
			return true
		}
	}
	return false
}

func catalogRowNameKey(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}

func effectiveCatalogRowName(library catalogLibrary, row catalogRow) string {
	name := strings.TrimSpace(row.Name)
	prefix := library.Prefix == nil || *library.Prefix
	if row.Prefix != nil {
		prefix = *row.Prefix
	}
	libraryName := strings.TrimSpace(library.Name)
	libraryKey := catalogRowNameKey(libraryName)
	if prefix && libraryKey != "" && !strings.HasPrefix(catalogRowNameKey(name), libraryKey+" · ") {
		name = libraryName + " · " + name
	}
	return name
}

func catalogLintRowLabel(row CatalogLintRow) string {
	name := strings.TrimSpace(row.Name)
	library := strings.TrimSpace(row.Library)
	if library == "" || strings.HasPrefix(name, library+" · ") {
		return name
	}
	return library + " · " + name
}

// legacyCatalogWarning formats a warning for the string-only CatalogLint
// returned by config/check and save.
func legacyCatalogWarning(warning CatalogLintWarning) string {
	label := func(index int) string {
		if index >= len(warning.Rows) {
			return ""
		}
		return catalogLintRowLabel(warning.Rows[index])
	}
	switch warning.Code {
	case lintCodeRowsOverlap:
		return fmt.Sprintf("Rækkerne %q og %q viser næsten de samme titler (%d %% fælles).", label(0), label(1), warning.Percent)
	case lintCodeRowEmpty:
		return fmt.Sprintf("Rækken %q er skjult – tom og vises ikke i Nuvio, før den får titler igen.", label(0))
	case lintCodeRowTooFew:
		return fmt.Sprintf("Rækken %q viser kun %d titler (færre end %d).", label(0), warning.Count, catalogLintMinTitles)
	case lintCodeDuplicateName:
		library, name := "", ""
		if len(warning.Rows) > 0 {
			library, name = warning.Rows[0].Library, warning.Rows[0].Name
		}
		return fmt.Sprintf("Biblioteket %q har %d rækker med samme navn (%q).", library, warning.Count, name)
	case lintCodeKidsTalkSoap:
		return fmt.Sprintf("Rækken %q indeholder %d titler, der er talkshow eller sæbeopera.", label(0), warning.Count)
	case lintCodeKidsAgeAbove:
		return fmt.Sprintf("Rækken %q indeholder %d titler over aldersgrænsen på %d år.", label(0), warning.Count, warning.AgeLimit)
	case lintCodeSnapshotMissing:
		return "Kataloget er ikke bygget endnu; rækkerne kan ikke tjekkes for titler, overlap og alder før næste bygning."
	default:
		return warning.Code
	}
}
