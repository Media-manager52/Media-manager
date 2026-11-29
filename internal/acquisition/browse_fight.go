package acquisition

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/releases"
)

// fightCard is a UFC event as IMDb/TMDB name it and as uploads name it. IMDb
// says "UFC 322: Della Maddalena vs. Makhachev" and "UFC Fight Night: Oliveira
// vs. Gamrot"; uploads say UFC.322.PPV, UFC.322.Prelims and
// UFC.Fight.Night.293.Cortes-Acosta.vs.Walker. A numbered card is found by its
// number, a Fight Night without one by the fighters' surnames (the approach
// Sportarr uses as well).
type fightCard struct {
	fightNight bool
	number     int
	surnames   []string
}

var (
	ufcFightNightNumber = regexp.MustCompile(`(?i)^UFC\s*:?\s*Fight\s+Night\s*:?\s*(\d{1,3})\b`)
	ufcFightNight       = regexp.MustCompile(`(?i)^UFC\s*:?\s*Fight\s+Night\b`)
	ufcNumber           = regexp.MustCompile(`(?i)^UFC\s*:?\s*(\d{1,3})\b`)
	fightersInTitle     = regexp.MustCompile(`(?i)^[^:]*:\s*(.+?)\s+vs\.?\s+(.+?)\s*$`)
)

func parseFightCard(title string) (fightCard, bool) {
	title = strings.TrimSpace(title)
	if m := ufcFightNightNumber.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fightCard{fightNight: true, number: n}, n > 0
	}
	if ufcFightNight.MatchString(title) {
		m := fightersInTitle.FindStringSubmatch(title)
		if m == nil {
			return fightCard{}, false
		}
		a, b := lastWord(m[1]), lastWord(m[2])
		return fightCard{fightNight: true, surnames: []string{a, b}}, a != "" && b != ""
	}
	if m := ufcNumber.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fightCard{number: n}, n > 0
	}
	return fightCard{}, false
}

func lastWord(text string) string {
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(text)))
	if len(words) == 0 {
		return ""
	}
	return words[len(words)-1]
}

// query is the one free-text search for the card.
func (c fightCard) query() string {
	switch {
	case c.fightNight && c.number > 0:
		return "UFC Fight Night " + strconv.Itoa(c.number)
	case c.fightNight:
		return "UFC Fight Night " + strings.Join(c.surnames, " ")
	default:
		return "UFC " + strconv.Itoa(c.number)
	}
}

// matches accepts any part of the card (main card, prelims, early prelims);
// sportsEventExtra removes the shows around it.
func (c fightCard) matches(releaseTitle string) bool {
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(releaseTitle)))
	if len(words) < 2 || words[0] != "ufc" {
		return false
	}
	fightNight := len(words) >= 3 && words[1] == "fight" && words[2] == "night"
	if fightNight != c.fightNight {
		return false
	}
	if !c.fightNight {
		return words[1] == strconv.Itoa(c.number)
	}
	if c.number > 0 {
		return len(words) >= 4 && words[3] == strconv.Itoa(c.number)
	}
	found := 0
	for _, surname := range c.surnames {
		for _, word := range words[3:] {
			if word == surname {
				found++
				break
			}
		}
	}
	return found == len(c.surnames)
}
