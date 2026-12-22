package stremio

import (
	"encoding/json"
	"os"
	"strings"
)

// searchCatalogSuffix names a library's search-only catalog.
const searchCatalogSuffix = "-search"

func loadCatalogSet(path string) (*catalogSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var file catalogConfigFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	set := &catalogSet{byID: map[string]catalogDefinition{}, episodesExclude: map[string]bool{}}
	for _, id := range file.EpisodesExclude {
		set.episodesExclude[strings.TrimSpace(id)] = true
	}
	for _, library := range file.Libraries {
		if library.Type != "movie" && library.Type != "series" {
			logf("catalog config: skipping %q: type must be movie or series", library.Name)
			continue
		}
		prefix := library.Prefix == nil || *library.Prefix
		info := catalogLibraryInfo{ID: strings.TrimSpace(library.ID), Name: strings.TrimSpace(library.Name), Type: library.Type, Teen: library.Teen}
		hasSnapshotRows := false
		for _, row := range library.Rows {
			enabled := row.Enabled == nil || *row.Enabled
			if !enabled {
				continue
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if _, exists := set.byID[id]; exists {
				logf("catalog config: duplicate catalog id %q", id)
				continue
			}
			name := strings.TrimSpace(row.Name)
			short := strings.TrimPrefix(name, library.Name+" · ")
			rowPrefix := prefix
			if row.Prefix != nil {
				rowPrefix = *row.Prefix
			}
			if rowPrefix && !strings.HasPrefix(name, library.Name+" · ") {
				name = library.Name + " · " + name
			}
			filter := catalogFilter{All: []catalogFilter{library.Match, row.Match}}
			limit := row.Limit
			if limit <= 0 {
				limit = 30
			}
			if limit > catalogPageSize {
				limit = catalogPageSize
			}
			episodes := strings.TrimSpace(row.Episodes)
			if episodes != "" && (library.Type != "series" || (episodes != episodesNew && episodes != episodesUpcoming)) {
				logf("catalog config: skipping %q: episodes must be %q or %q on a series library", id, episodesNew, episodesUpcoming)
				continue
			}
			playback := strings.TrimSpace(row.Playback)
			if playback != "" && playback != playbackFamilyPopular {
				logf("catalog config: skipping %q: unknown playback source %q", id, playback)
				continue
			}
			if episodes == "" && playback == "" {
				hasSnapshotRows = true
			}
			set.defs = append(set.defs, catalogDefinition{ID: id, Type: library.Type, Name: name, Filter: filter, Sort: row.Sort, Limit: limit, ShortName: short, Home: row.Home, HomeMonths: row.HomeMonths, Library: info.ID, Episodes: episodes, Days: row.Days, Playback: playback, Shelf: info.Name})
			set.byID[id] = set.defs[len(set.defs)-1]
			info.Rows = append(info.Rows, id)
		}
		if info.ID == "" || info.Name == "" || len(info.Rows) == 0 {
			continue
		}
		if hasSnapshotRows {
			searchID := info.ID + searchCatalogSuffix
			if _, exists := set.byID[searchID]; exists {
				// The library itself must stay: it says whether the row is for teenagers.
				logf("catalog config: no search in %q: a row already has the id %q", info.ID, searchID)
			} else {
				search := catalogDefinition{ID: searchID, Type: library.Type, Name: info.Name, ShortName: info.Name, Filter: library.Match, Limit: catalogPageSize, Library: info.ID, Search: true}
				set.defs = append(set.defs, search)
				set.byID[searchID] = search
			}
		}
		set.libraries = append(set.libraries, info)
	}
	return set, nil
}
func slug(value string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
