package stremio

import (
	"fmt"
	"regexp"
	"sort"
	"time"
)

var (
	daWeekdays = []string{"Søn.", "Man.", "Tir.", "Ons.", "Tor.", "Fre.", "Lør."}
	daMonths   = []string{"jan.", "feb.", "mar.", "apr.", "maj", "jun.", "jul.", "aug.", "sep.", "okt.", "nov.", "dec."}
	// Episode titles that say nothing beyond the number.
	genericEpisodeTitle = regexp.MustCompile(`(?i)^(episode|afsnit|episodio|folge|aflevering|avsnitt|jakso)\s*\d+$|^(tba|tbd|tbc)$`)
)

// airLabel renders an air date relative to today the way the Plex rows do:
// "I dag", "I morgen", "I går", else "Søn. 11. okt." (year added outside
// the current one).
func airLabel(air string, today time.Time) string {
	day, ok := parseAirDate(air)
	if !ok {
		return ""
	}
	switch int(day.Sub(today).Hours() / 24) {
	case 0:
		return "I dag"
	case 1:
		return "I morgen"
	case -1:
		return "I går"
	}
	label := fmt.Sprintf("%s %d. %s", daWeekdays[day.Weekday()], day.Day(), daMonths[day.Month()-1])
	if day.Year() != today.Year() {
		label += fmt.Sprintf(" %d", day.Year())
	}
	return label
}

func episodeCode(e *airedEpisode) string { return fmt.Sprintf("S%d E%d", e.Season, e.Episode) }

func episodeTitle(e *airedEpisode) string {
	if e.Name == "" || genericEpisodeTitle.MatchString(e.Name) {
		return ""
	}
	return e.Name
}

type episodeCard struct {
	item    catalogSnapshotItem
	show    showSchedule
	episode *airedEpisode
	day     time.Time
}

// episodeCards lists the row's shows: "new" ones aired in the last days,
// newest first; "upcoming" ones in the coming days, soonest first.
func (a *addon) episodeCards(library, mode string, days int) []episodeCard {
	if a.episodes == nil {
		return nil
	}
	today := a.episodes.today()
	cards := []episodeCard{}
	for _, item := range a.episodeShows(library) {
		show, ok := a.episodes.get(item.ID)
		if !ok {
			continue
		}
		var episode *airedEpisode
		if mode == episodesNew {
			episode = show.latest(today, airsSameDay(item))
		} else {
			episode = show.upcoming(today, airsSameDay(item))
		}
		if episode == nil {
			continue
		}
		day, _ := parseAirDate(episode.AirDate)
		distance := day.Sub(today)
		if distance < 0 {
			distance = -distance
		}
		if days > 0 && distance > time.Duration(days)*24*time.Hour {
			continue
		}
		cards = append(cards, episodeCard{item: item, show: show, episode: episode, day: day})
	}
	// Same day: library order, so Danish series come before English ones.
	sort.SliceStable(cards, func(i, j int) bool {
		if mode == episodesNew {
			return cards[i].day.After(cards[j].day)
		}
		return cards[i].day.Before(cards[j].day)
	})
	return cards
}

func (a *addon) episodeMeta(card episodeCard, mode string) map[string]any {
	today := a.episodes.today()
	label := airLabel(card.episode.AirDate, today)
	code := episodeCode(card.episode)
	poster := card.item.Poster
	if poster == "" {
		poster = "https://images.metahub.space/poster/medium/" + card.item.ID + "/img"
	}
	lead := "Nyt afsnit"
	if mode == episodesUpcoming {
		lead = "Næste afsnit"
	}
	headline := lead + ": " + code
	if title := episodeTitle(card.episode); title != "" {
		headline += " «" + title + "»"
	}
	headline += " · " + label
	description := headline
	if overview := card.episode.Overview; overview != "" {
		description += "\n\n" + overview
	} else if card.item.Description != "" {
		description += "\n\n" + card.item.Description
	}
	meta := map[string]any{
		"id":          card.item.ID,
		"type":        "series",
		"name":        card.item.Name,
		"poster":      poster,
		"releaseInfo": label + " · " + code,
		"description": description,
	}
	if card.show.Backdrop != "" {
		meta["background"] = card.show.Backdrop
	}
	if len(card.item.Genres) > 0 {
		meta["genres"] = card.item.Genres
	}
	if card.item.IMDbRating != nil {
		meta["imdbRating"] = fmt.Sprintf("%.1f", *card.item.IMDbRating)
	}
	return meta
}
