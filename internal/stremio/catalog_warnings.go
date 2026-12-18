package stremio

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
