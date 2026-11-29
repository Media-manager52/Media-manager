package acquisition

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/releases"
)

// boxingCard is a boxing fight from the viewer's sports menu: event id
// "boxing:2026-10-31" and title "Canelo Álvarez vs. Christian Mbilli". Boxing
// has no card numbers; uploads name the fight by its fighters and usually
// the US date (Boxing.2026.10.31.Canelo.Alvarez.vs.Christian.Mbilli) or the
// year (Jake.Paul.vs.Mike.Tyson.2024.1080p.NF.WEB-DL), filed as TV/Sport or
// as a film.
type boxingCard struct {
	date     time.Time
	surnames []string
}

const boxingEventPrefix = "boxing:"

// boxingCategories are the Newznab TV and movie roots.
var boxingCategories = []int{5000, 2000}

var (
	boxingFighters = regexp.MustCompile(`(?i)^(?:[^:]*:\s*)?(.+?)\s+vs\.?\s+(.+?)\s*$`)
	boxingDate     = regexp.MustCompile(`(?:^|[ ])((?:19|20)\d{2}) (\d{2}) (\d{2})(?:[ ]|$)`)
	boxingEpisode  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s\d{1,3}e\d{1,4}(?:[^0-9]|$)`)
	boxingYear     = regexp.MustCompile(`(?:^|[ ])((?:19|20)\d{2})(?:[ ]|$)`)
)

func parseBoxingCard(in BrowseInput) (boxingCard, bool) {
	if !strings.HasPrefix(in.Event, boxingEventPrefix) {
		return boxingCard{}, false
	}
	date, err := time.Parse("2006-01-02", strings.TrimPrefix(in.Event, boxingEventPrefix))
	if err != nil {
		return boxingCard{}, false
	}
	m := boxingFighters.FindStringSubmatch(strings.TrimSpace(in.Title))
	if m == nil {
		return boxingCard{}, false
	}
	a, b := lastWord(m[1]), lastWord(m[2])
	if a == "" || b == "" || a == b {
		return boxingCard{}, false
	}
	return boxingCard{date: date, surnames: []string{a, b}}, true
}

func (c boxingCard) query() string { return strings.Join(c.surnames, " ") }

// matches accepts an upload naming both fighters with "vs" between them,
// whose date is within a day of the fight (time zones) or, without a date,
// whose year is the fight's; an upload with neither is accepted.
func (c boxingCard) matches(releaseTitle string) bool {
	if boxingEpisode.MatchString(releaseTitle) {
		return false // a TV episode titled "Flores vs. Flores"
	}
	text := " " + strings.Join(strings.Fields(strings.ToLower(releases.SearchQueryTitle(foldAccents(releaseTitle)))), " ") + " "
	words := strings.Fields(text)
	position := func(word string) int {
		for i, w := range words {
			if w == word {
				return i
			}
		}
		return -1
	}
	a, b, vs := position(c.surnames[0]), position(c.surnames[1]), position("vs")
	if a < 0 || b < 0 || vs < 0 || vs < min(a, b) || vs > max(a, b) {
		return false
	}
	if m := boxingDate.FindStringSubmatch(text); m != nil {
		uploaded, err := time.Parse("2006 01 02", m[1]+" "+m[2]+" "+m[3])
		if err != nil {
			return false
		}
		difference := uploaded.Sub(c.date)
		return difference >= -24*time.Hour && difference <= 24*time.Hour
	}
	if m := boxingYear.FindAllStringSubmatch(text, -1); m != nil {
		for _, year := range m {
			if year[1] == strconv.Itoa(c.date.Year()) {
				return true
			}
		}
		return false
	}
	// Promotion series name the card by number instead
	// (Zuffa.Boxing.13.Adames.vs.Warburton): both fighters are enough.
	return true
}

func (s *BrowseService) searchBoxing(ctx context.Context, client *newznab.Client, card boxingCard) ([]releases.Observation, error) {
	request := newznab.SearchRequest{Mode: "search", Params: []newznab.Param{{Name: "q", Value: card.query()}}, Categories: boxingCategories, Limit: defaultSearchPageLimit, Extended: true}
	return client.BrowseSearch(ctx, request)
}
