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
