package stremio

// Manifest lists each catalog once: every row under its library's shelf in
// config order, then the search-only catalogs. showInHome marks the rows for
// the front page. A row must never be listed a second time under its media
// type: apps that ignore showInHome then show the same catalog twice. Nuvio
// adds the type to a front-page row's title ("DR - Danske serier"), so the
// short name is enough. genres holds a row's genre picker options
// (catalogExtras).
func (s *catalogSet) Manifest(genres map[string][]string) []map[string]any {
	if s == nil {
		return nil
	}
	rows := make([]map[string]any, 0, len(s.defs))
	search := []map[string]any{}
	for _, def := range s.defs {
		if def.Playback != "" {
			// Filled from playback history; the addon lists it only when it
			// has enough titles (family_popular.go).
			continue
		}
		if def.Search {
			// Search-only: never a home row, and one search row per library.
			search = append(search, map[string]any{
				"type": def.Type,
				"id":   def.ID,
				"name": def.Name,
				"extra": []map[string]any{
					{"name": "search", "isRequired": true},
					{"name": "skip", "isRequired": false},
				},
			})
			continue
		}
		home := def.showInHome(catalogNow())
		rows = append(rows, map[string]any{
			"type":       def.manifestType(),
			"id":         def.ID,
			"name":       def.manifestName(home),
			"showInHome": home,
			"extra":      catalogExtras(genres[def.ID]),
		})
	}
	return append(rows, search...)
}

// Libraries returns the configured libraries in config order.
func (s *catalogSet) Libraries() []catalogLibraryInfo {
	if s == nil {
		return nil
	}
	return s.libraries
}

func (s *catalogSet) Lookup(id string) (catalogDefinition, bool) {
	if s == nil {
		return catalogDefinition{}, false
	}
	def, ok := s.byID[id]
	return def, ok
}
