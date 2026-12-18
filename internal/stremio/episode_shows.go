package stremio

import "strings"

// episodeShows lists the series behind the libraries' episode rows, each
// once, in library and row order. library "" means every such library.
func (a *addon) episodeShows(library string) []catalogSnapshotItem {
	snapshot := a.currentSnapshot()
	if snapshot == nil || a.cat() == nil {
		return nil
	}
	withEpisodes := map[string]bool{}
	for _, def := range a.cat().defs {
		if def.Episodes != "" && (library == "" || def.Library == library) {
			withEpisodes[def.Library] = true
		}
	}
	seen := map[string]bool{}
	out := []catalogSnapshotItem{}
	for _, lib := range a.cat().Libraries() {
		if !withEpisodes[lib.ID] || lib.Type != "series" {
			continue
		}
		for _, row := range lib.Rows {
			for _, item := range snapshot.Catalogs[row] {
				if item.ID == "" || seen[item.ID] || (item.Type != "" && item.Type != "series") || a.skipEpisodes(item) {
					continue
				}
				seen[item.ID] = true
				out = append(out, item)
			}
		}
	}
	return out
}

// episodeSkipGenres are the TMDB genres of shows with an episode nearly
// every day (talk shows, news, soaps) and, on the main profile, of
// children's programmes. They would fill both rows and push the series the
// rows are for out of sight. The kids profile's rows are for kids' series.
var episodeSkipGenres = map[string]bool{"talk": true, "news": true, "soap": true, "kids": true}

// nordicLanguages keep their reality shows (Robinson, Den store bagedyst) in
// the main profile's episode rows; foreign reality (The Voice, WWE Raw) goes.
var nordicLanguages = map[string]bool{"da": true, "sv": true, "no": true, "nb": true, "nn": true}

func (a *addon) skipEpisodes(item catalogSnapshotItem) bool {
	if a.cat() != nil && a.cat().episodesExclude[item.ID] {
		return true
	}
	return dailyShow(item, a.cfg.KidsMode)
}

func dailyShow(item catalogSnapshotItem, kids bool) bool {
	has := map[string]bool{}
	for _, genre := range item.Genres {
		genre = strings.ToLower(strings.TrimSpace(genre))
		if episodeSkipGenres[genre] && !(kids && genre == "kids") {
			return true
		}
		has[genre] = true
	}
	if kids {
		return false
	}
	// Cartoons for children (SpongeBob, Phineas and Ferb) on the main profile.
	if has["animation"] && has["family"] {
		return true
	}
	language := strings.ToLower(strings.TrimSpace(item.Language))
	return has["reality"] && language != "" && !nordicLanguages[language]
}
