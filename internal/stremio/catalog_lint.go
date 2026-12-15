package stremio

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// CatalogLint is the check of new settings before they are saved, in the
// original string-only shape. CheckCatalogConfig and SaveCatalogConfig keep
// returning it; the catalog linter endpoint uses CatalogLintReport instead so
// the UI can point at the affected rows.
type CatalogLint struct {
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
	Rows     int      `json:"rows"`
}

// CatalogLintRow identifies one affected row in a catalog linter warning.
type CatalogLintRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Library string `json:"library"`
}

// CatalogLintWarning is one non-blocking finding of the catalog linter.
// Codes are stable API values; web/src/i18n.ts turns them into Danish.
type CatalogLintWarning struct {
	Code     string           `json:"code"`
	Rows     []CatalogLintRow `json:"rows"`
	Count    int              `json:"count,omitempty"`
	Limit    int              `json:"limit,omitempty"`
	Percent  int              `json:"percent,omitempty"`
	AgeLimit int              `json:"age_limit,omitempty"`
	Titles   []string         `json:"titles,omitempty"`
}

// CatalogLintReport is the result of POST /api/v1/system/catalogs/{profile}/lint.
type CatalogLintReport struct {
	Errors   []string             `json:"errors"`
	Warnings []CatalogLintWarning `json:"warnings"`
	Rows     int                  `json:"rows"`
}

const (
	catalogLintMinTitles    = 5
	catalogLintOverlapPct   = 60
	catalogLintTitleSamples = 3
	catalogDefaultRowLimit  = 30

	lintCodeRowEmpty        = "catalog_row_empty"
	lintCodeRowTooFew       = "catalog_row_too_few"
	lintCodeRowsOverlap     = "catalog_rows_overlap"
	lintCodeDuplicateName   = "catalog_row_duplicate_name"
	lintCodeKidsTalkSoap    = "catalog_kids_talk_soap"
	lintCodeKidsAgeAbove    = "catalog_kids_age_above_limit"
	lintCodeSnapshotMissing = "catalog_snapshot_missing"
)

type lintedRow struct {
	ref     CatalogLintRow
	library catalogLibrary
	row     catalogRow
	items   []catalogSnapshotItem
	ids     map[string]bool
	episode bool
	checked bool
}

// lintCatalogConfig is the string-only view used by the save path.
func lintCatalogConfig(raw []byte, snapshot *catalogSnapshot, kids bool) CatalogLint {
	report := lintCatalogReport(raw, snapshot, kids)
	lint := CatalogLint{Errors: report.Errors, Warnings: []string{}, Rows: report.Rows}
	for _, warning := range report.Warnings {
		lint.Warnings = append(lint.Warnings, legacyCatalogWarning(warning))
	}
	return lint
}

// lintCatalogReport validates proposed settings and finds advisory warnings
// using the current snapshot. Errors block saving; warnings never do.
func lintCatalogReport(raw []byte, snapshot *catalogSnapshot, kids bool) CatalogLintReport {
	report := CatalogLintReport{Errors: []string{}, Warnings: []CatalogLintWarning{}}
	var file catalogConfigFile
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&file); err != nil {
		report.Errors = append(report.Errors, "Indstillingerne er ikke gyldig JSON: "+err.Error())
		return report
	}
	if len(file.Libraries) == 0 {
		report.Errors = append(report.Errors, "Der er ingen biblioteker.")
	}
	totalRows := 0
	for _, library := range file.Libraries {
		totalRows += len(library.Rows)
	}
	if len(file.Libraries) > 0 && totalRows == 0 {
		report.Errors = append(report.Errors, "Kataloget skal have mindst én række.")
	}
	ids := map[string]string{}
	libraryIDs := map[string]bool{}
	rows := []lintedRow{}
	duplicates := []CatalogLintWarning{}
	for _, library := range file.Libraries {
		libraryName := strings.TrimSpace(library.Name)
		if strings.TrimSpace(library.ID) == "" || libraryName == "" {
			report.Errors = append(report.Errors, "Et bibliotek mangler id eller navn.")
		}
		if libraryIDs[library.ID] {
			report.Errors = append(report.Errors, fmt.Sprintf("Biblioteket %q findes to gange.", library.ID))
		}
		libraryIDs[library.ID] = true
		if library.Type != "movie" && library.Type != "series" {
			report.Errors = append(report.Errors, fmt.Sprintf("Biblioteket %q skal være film (movie) eller serier (series).", libraryName))
		}
		libRows := []lintedRow{}
		for _, row := range library.Rows {
			if row.Enabled != nil && !*row.Enabled {
				continue
			}
			rowName := strings.TrimSpace(row.Name)
			if rowName == "" {
				report.Errors = append(report.Errors, fmt.Sprintf("En række i %q mangler et navn.", libraryName))
				continue
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if other, ok := ids[id]; ok {
				report.Errors = append(report.Errors, fmt.Sprintf("Rækkerne %q og %q har samme id (%s).", other, rowName, id))
				continue
			}
			ids[id] = rowName
			report.Rows++
			valid := true
			episodes := strings.TrimSpace(row.Episodes)
			if episodes != "" && episodes != episodesNew && episodes != episodesUpcoming {
				report.Errors = append(report.Errors, fmt.Sprintf("Rækken %q: episodes skal være new eller upcoming.", rowName))
				valid = false
			}
			playback := strings.TrimSpace(row.Playback)
			if playback != "" && playback != playbackFamilyPopular {
				report.Errors = append(report.Errors, fmt.Sprintf("Rækken %q: playback skal være %s.", rowName, playbackFamilyPopular))
				valid = false
			}
			for _, month := range row.HomeMonths {
				if month < 1 || month > 12 {
					report.Errors = append(report.Errors, fmt.Sprintf("Rækken %q: home_months skal være 1-12.", rowName))
					break
				}
			}
			lr := lintedRow{
				ref:     CatalogLintRow{ID: id, Name: rowName, Library: libraryName},
				library: library,
				row:     row,
				episode: episodes != "" || playback != "",
			}
			if valid && !lr.episode && snapshot != nil {
				lr.items = limitCatalogRowItems(snapshotRowItems(snapshot, id, library.Type), row.Limit)
				lr.ids = catalogItemIDSet(lr.items)
				lr.checked = true
			}
			libRows = append(libRows, lr)
			rows = append(rows, lr)
		}
		duplicates = append(duplicates, lintDuplicateRowNames(libRows)...)
	}

	for _, row := range rows {
		if !row.checked {
			continue
		}
		// Rows with fewer than five titles barely fill a shelf; an empty row
		// is the strongest case of the same problem.
		if len(row.items) == 0 {
			report.Warnings = append(report.Warnings, CatalogLintWarning{Code: lintCodeRowEmpty, Rows: []CatalogLintRow{row.ref}})
		} else if len(row.items) < catalogLintMinTitles {
			report.Warnings = append(report.Warnings, CatalogLintWarning{
				Code: lintCodeRowTooFew, Rows: []CatalogLintRow{row.ref}, Count: len(row.items), Limit: catalogLintMinTitles,
			})
		}
		if kids {
			report.Warnings = append(report.Warnings, lintKidsRowWarnings(file.Match, row)...)
		}
	}
	report.Warnings = append(report.Warnings, duplicates...)
	if snapshot != nil {
		report.Warnings = append(report.Warnings, lintRowOverlaps(rows)...)
	} else if report.Rows > 0 {
		report.Warnings = append(report.Warnings, CatalogLintWarning{Code: lintCodeSnapshotMissing, Rows: []CatalogLintRow{}})
	}
	return report
}

// lintDuplicateRowNames finds two visible rows in one library whose names
// collide. The same short name in two libraries is normal: each library is
// its own shelf ("Populære" under Børnefilm and under Børneserier).
func lintDuplicateRowNames(rows []lintedRow) []CatalogLintWarning {
	groups := map[string][]CatalogLintRow{}
	order := []string{}
	for _, row := range rows {
		// Use the name Nuvio shows inside the shelf: a row already named
		// "Børnefilm · Populære" and one named "Populære" collide there.
		// Case and repeated whitespace do not make two names distinct.
		name := catalogRowNameKey(effectiveCatalogRowName(row.library, row.row))
		if name == "" {
			continue
		}
		if _, seen := groups[name]; !seen {
			order = append(order, name)
		}
		groups[name] = append(groups[name], row.ref)
	}
	var warnings []CatalogLintWarning
	for _, key := range order {
		group := groups[key]
		if len(group) < 2 {
			continue
		}
		warnings = append(warnings, CatalogLintWarning{
			Code: lintCodeDuplicateName, Rows: group, Count: len(group),
		})
	}
	return warnings
}

// lintRowOverlaps flags row pairs that mostly show the same titles. Like the
// earlier check, it compares the shared titles with both rows together so a
// small row inside a big one (James Bond inside Action) is allowed; two rows
// that share more than 60 % of their combined titles are not.
func lintRowOverlaps(rows []lintedRow) []CatalogLintWarning {
	candidates := make([]lintedRow, 0, len(rows))
	for _, row := range rows {
		if row.checked && len(row.ids) > 0 {
			candidates = append(candidates, row)
		}
	}
	var warnings []CatalogLintWarning
	for i, first := range candidates {
		for _, second := range candidates[i+1:] {
			shared := 0
			for id := range first.ids {
				if second.ids[id] {
					shared++
				}
			}
			union := len(first.ids) + len(second.ids) - shared
			if union == 0 || shared*100 <= union*catalogLintOverlapPct {
				continue
			}
			warnings = append(warnings, CatalogLintWarning{
				Code:    lintCodeRowsOverlap,
				Rows:    []CatalogLintRow{first.ref, second.ref},
				Percent: shared * 100 / union,
			})
		}
	}
	return warnings
}

// lintKidsRowWarnings reports talk shows, soap operas and titles above the
// row's age limit. The age limit is the strictest max_age in the profile,
// library and row filters (the same filters the snapshot generator applies).
func lintKidsRowWarnings(profileMatch catalogFilter, row lintedRow) []CatalogLintWarning {
	if len(row.items) == 0 {
		return nil
	}
	var warnings []CatalogLintWarning
	leaks := 0
	leakTitles := []string{}
	for _, item := range row.items {
		if isTalkOrSoap(item) {
			leaks++
			if title := catalogItemTitle(item); title != "" && len(leakTitles) < catalogLintTitleSamples {
				leakTitles = append(leakTitles, title)
			}
		}
	}
	if leaks > 0 {
		warnings = append(warnings, CatalogLintWarning{
			Code: lintCodeKidsTalkSoap, Rows: []CatalogLintRow{row.ref}, Count: leaks, Titles: leakTitles,
		})
	}
	limit, ok := catalogRowAgeLimit(profileMatch, row.library.Match, row.row.Match)
	if !ok {
		return warnings
	}
	over := 0
	overTitles := []string{}
	for _, item := range row.items {
		if item.Age == nil || *item.Age <= limit {
			continue
		}
		over++
		if title := catalogItemTitle(item); title != "" && len(overTitles) < catalogLintTitleSamples {
			overTitles = append(overTitles, title)
		}
	}
	if over > 0 {
		warnings = append(warnings, CatalogLintWarning{
			Code: lintCodeKidsAgeAbove, Rows: []CatalogLintRow{row.ref}, Count: over, AgeLimit: limit, Titles: overTitles,
		})
	}
	return warnings
}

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
