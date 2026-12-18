package stremio

import (
	"fmt"
	"sort"
)

// premeasureRows are the rows whose first screen is pre-measured.
func (a *addon) premeasureRows() []string {
	if len(a.cfg.PremeasureRows) > 0 {
		return a.cfg.PremeasureRows
	}
	if a.cat() == nil {
		return nil
	}
	teen := a.teenLibraries()
	var rows []string
	for _, def := range a.cat().defs {
		if def.Home && (def.Type == "movie" || def.Type == "series") && !def.Search && def.Episodes == "" && !teen[def.Library] {
			rows = append(rows, def.ID)
		}
	}
	return rows
}

func (a *addon) teenLibraries() map[string]bool {
	teen := map[string]bool{}
	for _, library := range a.cat().Libraries() {
		if library.Teen {
			teen[library.ID] = true
		}
	}
	return teen
}

// catalogRows are every other row of the catalog: the configured rows'
// libraries order first, teen rows last, rows the configuration does not
// know (sorted) at the end.
func (a *addon) catalogRows(snapshot *catalogSnapshot) []string {
	seen := map[string]bool{}
	var rows, teenRows []string
	if a.cat() != nil {
		teen := a.teenLibraries()
		for _, def := range a.cat().defs {
			if def.Search || def.Episodes != "" || seen[def.ID] {
				continue
			}
			seen[def.ID] = true
			if teen[def.Library] {
				teenRows = append(teenRows, def.ID)
			} else {
				rows = append(rows, def.ID)
			}
		}
	}
	var rest []string
	for id := range snapshot.Catalogs {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(append(rows, teenRows...), rest...)
}

// premeasureFilms lists the kids films in the order of a run, each once.
func (a *addon) premeasureFilms() []premeasureFilm {
	snapshot := a.currentSnapshot()
	if snapshot == nil {
		return nil
	}
	depth := a.cfg.PremeasureDepth
	if depth < 1 {
		depth = premeasureDefaultDepth
	}
	index := map[string]int{}
	var films []premeasureFilm
	add := func(row string, position int, item catalogSnapshotItem, film premeasureFilm) {
		kind := item.Type
		if kind == "" {
			kind = "movie"
		}
		if kind != "movie" && kind != "series" || !imdbIDPattern.MatchString(item.ID) {
			return
		}
		place := fmt.Sprintf("%s #%d", row, position+1)
		if i, ok := index[item.ID]; ok {
			if film.Phase == phaseFirstScreen {
				films[i].FirstScreen = true
			}
			if premeasurePriorityPhase(film.Phase) || !premeasurePriorityPhase(films[i].Phase) {
				films[i].Places = append(films[i].Places, place)
			}
			return
		}
		if !a.kidsAllowed(target{Kind: kind, IMDb: item.ID}) {
			return
		}
		film.ID, film.Kind, film.Name, film.Language = item.ID, kind, item.Name, item.Language
		film.FirstScreen = film.Phase == phaseFirstScreen
		index[item.ID] = len(films)
		film.Places = []string{place}
		films = append(films, film)
	}
	// Personal titles come first: Min liste before the next episode of a
	// series someone is watching. A saved series that is already being
	// watched uses its next episode rather than its first one.
	continuations := a.premeasureContinueWatching(snapshot)
	byID := make(map[string]premeasureContinuation, len(continuations))
	for _, next := range continuations {
		byID[next.Item.ID] = next
	}
	for position, item := range a.premeasureFavorites(snapshot) {
		film := premeasureFilm{Phase: phasePersonal, Personal: true}
		if item.Type == "series" {
			if next, ok := byID[item.ID]; ok {
				film.Season, film.Episode = next.Season, next.Episode
			}
		}
		add("Min liste", position, item, film)
	}
	for position, next := range continuations {
		if _, exists := index[next.Item.ID]; exists {
			continue
		}
		add("Fortsæt serie", position, next.Item, premeasureFilm{Phase: phasePersonal, Personal: true, Season: next.Season, Episode: next.Episode})
	}
	rows := a.premeasureRows()
	for _, row := range rows {
		for position, item := range snapshot.Catalogs[row] {
			if position < depth {
				add(row, position, item, premeasureFilm{Phase: phaseFirstScreen})
			}
		}
	}
	// On main, "home" scope stays bounded to the first screen of each home row
	// so nightly preparation finishes quickly with minimal grabs.
	if a.cfg.KidsMode || a.cfg.PremeasureCatalog {
		for _, row := range rows {
			for position, item := range snapshot.Catalogs[row] {
				if position >= depth {
					add(row, position, item, premeasureFilm{Phase: phaseHomeRows})
				}
			}
		}
	}
	if a.cfg.PremeasureCatalog {
		home := map[string]bool{}
		for _, row := range rows {
			home[row] = true
		}
		for _, row := range a.catalogRows(snapshot) {
			if home[row] {
				continue
			}
			for position, item := range snapshot.Catalogs[row] {
				add(row, position, item, premeasureFilm{Phase: phaseCatalog})
			}
		}
	}
	return films
}
