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
