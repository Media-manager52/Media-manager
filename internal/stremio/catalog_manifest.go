package stremio

// Manifest lists the catalogs: every row under its library's shelf (short
// name, never on the home screen), then the home rows a second time under
// their media type with the library in the name, then the search-only
// catalogs. Shelves come first so Nuvio's Discover lists the libraries in
// config order. genres holds a row's genre picker options (catalogExtras).
func (s *catalogSet) Manifest(genres map[string][]string) []map[string]any {
	if s == nil {
		return nil
	}
	shelves := make([]map[string]any, 0, len(s.defs))
	home := []map[string]any{}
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
		showHome := def.showInHome(catalogNow())
		shelf := def.Shelf
		if shelf == "" || shelf == def.Type {
			// No shelf of its own: one entry under the media type.
			name := def.ShortName
			if showHome {
				name = def.Name
			}
			home = append(home, map[string]any{
				"type":       def.Type,
				"id":         def.ID,
				"name":       name,
				"showInHome": showHome,
				"extra":      catalogExtras(genres[def.ID]),
			})
			continue
		}
		shelves = append(shelves, map[string]any{
			"type":       shelf,
			"id":         def.ID,
			"name":       def.ShortName,
			"showInHome": false,
			"extra":      catalogExtras(genres[def.ID]),
		})
		if showHome {
			// A front-page row needs its library in the name.
			home = append(home, map[string]any{
				"type":       def.Type,
				"id":         def.ID,
				"name":       def.Name,
				"showInHome": true,
				"extra":      catalogExtras(genres[def.ID]),
			})
		}
	}
	return append(append(shelves, home...), search...)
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
