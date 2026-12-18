package stremio

import (
	"strconv"
	"strings"
)

// nordicOriginalLanguages are the languages whose own name Danish and Nordic
// uploads use. TMDB's find endpoint answers with the English name, so
// Badehotellet came back as "Seaside Hotel" and the search found only British
// Channel 4 copies with burned-in English subtitles, while every Danish upload
// and OldBoys' complete seasons are named Badehotellet.
var nordicOriginalLanguages = map[string]bool{"da": true, "sv": true, "no": true, "nb": true, "nn": true}

// searchName picks the name releases are uploaded under: the original name for
// Nordic titles, otherwise TMDB's English name (scene names for Korean or
// French titles are English, not the original script).
func searchName(name, original, language string) string {
	if original = strings.TrimSpace(original); original != "" && nordicOriginalLanguages[strings.ToLower(language)] {
		return original
	}
	return name
}

func yearPrefix(value string) string {
	if len(value) >= 4 {
		if _, err := strconv.Atoi(value[:4]); err == nil {
			return value[:4]
		}
	}
	return ""
}

// tmdbDateFallbacks holds the other dates TMDB keeps for a title. Brand-new
// Danish TV (e.g. a TV 2 documentary added on its premiere day) often has an
// empty release_date or first_air_date while the regional release or the
// season air date is already filled in.
type tmdbDateFallbacks struct {
	ReleaseDates struct {
		Results []struct {
			Dates []struct {
				Date string `json:"release_date"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
	LastAirDate string `json:"last_air_date"`
	Seasons     []struct {
		Number  int    `json:"season_number"`
		AirDate string `json:"air_date"`
	} `json:"seasons"`
}

// date returns primary when it is a date, else the earliest fallback date
// (YYYY-MM-DD), or "" when TMDB has none.
func (f tmdbDateFallbacks) date(section, primary string) string {
	if yearPrefix(primary) != "" {
		return primary
	}
	earliest := ""
	consider := func(value string) {
		if len(value) >= 10 {
			value = value[:10]
		}
		if yearPrefix(value) != "" && len(value) == 10 && (earliest == "" || value < earliest) {
			earliest = value
		}
	}
	if section == "tv" {
		for _, season := range f.Seasons {
			if season.Number > 0 {
				consider(season.AirDate)
			}
		}
		if earliest == "" {
			consider(f.LastAirDate)
		}
		return earliest
	}
	for _, result := range f.ReleaseDates.Results {
		for _, release := range result.Dates {
			consider(release.Date)
		}
	}
	return earliest
}

// titleDate is the title's own date, else another date TMDB keeps for it,
// else the date its search result showed.
func (r *tmdbResolver) titleDate(section string, id int, primary string, fallbacks tmdbDateFallbacks) string {
	if date := fallbacks.date(section, primary); date != "" {
		return date
	}
	return r.searchDate(section, id)
}
