package acquisition

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

// sportsEventTitle matches wrestling and fight-sport events that TMDB and IMDb
// list as movies ("WWE Crown Jewel 2026") while Usenet files them as TV/Sport
// (category 5060) without an IMDb id, so a movie search never finds them.
var sportsEventTitle = regexp.MustCompile(`(?i)^(WWE|AEW|NXT|TNA|ROH|NJPW|UFC|Bellator|PFL)\b`)

// sportsEventExtra marks the separate shows uploaded next to an event: pre and
// post shows, WWE kickoffs, AEW Zero Hour and Buy-In, countdowns, UFC
// Embedded vlogs, press conferences, weigh-ins and media days.
var sportsEventExtra = regexp.MustCompile(`(?i)(?:^|[. _-])(?:(?:pre|post)[. _-]?show|kick[. _-]?off|zero[. _-]?hour|buy[. _-]?in|countdown|embedded|vlog|press[. _-]?conference|weigh[. _-]?ins?|media[. _-]?day)(?:[. _-]|$)`)

// sportsEventFullShow is an upload of the whole event that includes its
// pre-show ("AEW.Revolution.2026.PPV.with.Zero.Hour"); it is not an extra.
var sportsEventFullShow = regexp.MustCompile(`(?i)[. _-]with[. _-](?:the[. _-])?(?:zero[. _-]?hour|buy[. _-]?in|pre[. _-]?show|kick[. _-]?off)`)

func sportsExtra(title string) bool {
	return sportsEventExtra.MatchString(sportsEventFullShow.ReplaceAllString(title, " "))
}

// sportsEventCategories is the Newznab TV root; it includes TV/Sport (5060).
var sportsEventCategories = []int{5000}

// searchSportsEvent replaces the movie search for an event title: one free-text
// search in the TV categories, so it costs no extra API request.
func (s *BrowseService) searchSportsEvent(ctx context.Context, client *newznab.Client, media catalog.MediaItem) ([]releases.Observation, error) {
	if card, ok := parseFightCard(media.Title); ok {
		request := newznab.SearchRequest{Mode: "search", Params: []newznab.Param{{Name: "q", Value: card.query()}}, Categories: sportsEventCategories, Limit: defaultSearchPageLimit, Extended: true}
		return client.BrowseSearch(ctx, request)
	}
	query := releases.SearchQueryTitle(media.Title)
	if media.Year != nil && !strings.Contains(query, strconv.Itoa(int(*media.Year))) {
		query = fmt.Sprintf("%s %d", query, *media.Year)
	}
	request := newznab.SearchRequest{Mode: "search", Params: []newznab.Param{{Name: "q", Value: query}}, Categories: sportsEventCategories, Limit: defaultSearchPageLimit, Extended: true}
	return client.BrowseSearch(ctx, request)
}

// searchSportsEpisode asks for a weekly wrestling show by its air date
// ("WWE SmackDown 2026 11 27" finds WWE.Friday.Night.SmackDown.2026.11.27 too),
// in place of the season and episode searches, which never match those names.
func (s *BrowseService) searchSportsEpisode(ctx context.Context, client *newznab.Client, title, date string) ([]releases.Observation, error) {
	query := strings.Join(sportsEpisodeKeyWords(title), " ") + " " + strings.ReplaceAll(date, "-", " ")
	request := newznab.SearchRequest{Mode: "search", Params: []newznab.Param{{Name: "q", Value: query}}, Categories: sportsEventCategories, Limit: defaultSearchPageLimit, Extended: true}
	return client.BrowseSearch(ctx, request)
}

// searchSportsEpisodeDates searches the US date first and the UTC date only
// when the first has no upload of the episode. An episode the title page only
// knows by its date is sent as midnight UTC, which is the evening before in
// the US, so its real date is the second one. Some shows really do start at
// midnight UTC, so the time alone cannot tell the two apart.
func (s *BrowseService) searchSportsEpisodeDates(ctx context.Context, client *newznab.Client, media catalog.MediaItem, in BrowseInput, dates []string) ([]releases.Observation, error) {
	var found []releases.Observation
	for _, date := range dates {
		observations, err := s.searchSportsEpisode(ctx, client, sportsTitle(media, in), date)
		if err != nil {
			// Nothing matched so far, so an answer without this date would be
			// remembered as "no uploads".
			return nil, err
		}
		found = append(found, observations...)
		for _, observation := range observations {
			if match, ok := sportsEpisodeMatches(observation, media, in); ok && match {
				return found, nil
			}
		}
	}
	return found, nil
}

// eventDate is the date in an event_id ("wwe:2026-01-24").
func (in BrowseInput) eventDate() (time.Time, bool) {
	_, value, ok := strings.Cut(in.Event, ":")
	if !ok {
		return time.Time{}, false
	}
	date, err := time.Parse("2006-01-02", value)
	return date, err == nil
}

// sportsDateConflicts reports an upload dated more than a day from the
// event: WWE holds several Saturday Night's Main Events a year, all searched
// by the same name (WWE.Saturday.Nights.Main.Event.2026.05.23).
func sportsDateConflicts(releaseTitle string, event time.Time) bool {
	text := " " + strings.Join(strings.Fields(strings.ToLower(releases.SearchQueryTitle(releaseTitle))), " ") + " "
	m := boxingDate.FindStringSubmatch(text)
	if m == nil {
		return false
	}
	uploaded, err := time.Parse("2006 01 02", m[1]+" "+m[2]+" "+m[3])
	if err != nil {
		return false
	}
	difference := uploaded.Sub(event)
	return difference < -24*time.Hour || difference > 24*time.Hour
}

var sportsEpisodeDate = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d{2})[._ -](\d{2})[._ -](\d{2})(?:[^0-9]|$)`)

// sportsEpisodeMatches accepts a date-named wrestling upload of the requested
// broadcast. Groups spell the show differently (WWE.SmackDown, WWE.Friday.
// Night.SmackDown), so the words before the date must start with the title's
// first word and contain all its words in order, with at most two extra.
// ok is false when the name has no single date and normal matching applies.
func sportsEpisodeMatches(o releases.Observation, media catalog.MediaItem, in BrowseInput) (match, ok bool) {
	dates := in.airDates()
	name := sportsTitle(media, in)
	if in.Kind != catalog.KindSeries || len(dates) == 0 || name == "" {
		return false, false
	}
	found := sportsEpisodeDate.FindAllStringSubmatchIndex(o.Title, -1)
	if len(found) != 1 {
		return false, false
	}
	m := found[0]
	date := o.Title[m[2]:m[3]] + "-" + o.Title[m[4]:m[5]] + "-" + o.Title[m[6]:m[7]]
	if date != dates[0] && (len(dates) < 2 || date != dates[1]) {
		return false, true
	}
	if sportsExtra(o.Title[m[1]-1:]) {
		return false, true
	}
	if conflictingIMDb(o, in) {
		return false, true
	}
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(o.Title[:m[2]])))
	title := strings.Fields(strings.ToLower(releases.SearchQueryTitle(name)))
	key := sportsEpisodeKeyWords(strings.Join(title, " "))
	if len(key) == 0 || len(words) == 0 || words[0] != key[0] || words[len(words)-1] != key[len(key)-1] {
		return false, true
	}
	known := map[string]bool{}
	for _, word := range title {
		known[word] = true
	}
	extra := 0
	for _, word := range words {
		if !known[word] {
			extra++
		}
	}
	return extra <= 1, true
}

// sportsTitle is the first name that marks a wrestling or fight-sport title:
// the viewer's name, then the saved ones. A library item can be saved under a
// bare name (TMDB calls WWE Raw "Raw") while the viewer sends IMDb's
// "WWE Monday Night RAW".
func sportsTitle(media catalog.MediaItem, in BrowseInput) string {
	for _, title := range append([]string{in.Title, media.Title}, media.SavedTitles()...) {
		if title = strings.TrimSpace(title); sportsEventTitle.MatchString(title) {
			return title
		}
	}
	return ""
}

// sportsEpisodeKeyWords shortens a weekly show's name to its first and last
// word: TMDB says "WWE Friday Night SmackDown" while most uploads are
// WWE.SmackDown.<date>, and a full-text search needs every word it is given.
func sportsEpisodeKeyWords(title string) []string {
	words := strings.Fields(releases.SearchQueryTitle(title))
	if len(words) > 2 {
		words = []string{words[0], words[len(words)-1]}
	}
	return words
}
