package acquisition

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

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
	// network is "espn", "abc" or "fox" for the cards that were named after
	// their broadcaster until 2025 ("UFC on ESPN: Taira vs. Park"); uploads
	// call them UFC.on.ESPN.70.Taira.vs.Park or UFC.Fight.Night.Taira.vs.Park.
	network  string
	number   int
	surnames []string
	// named is a special card without a number of its own, "UFC Freedom
	// 250": the words after UFC that every upload starts with
	// (UFC.Freedom.250.Topuria.vs.Gaethje), searched without a year.
	named []string
}

var (
	ufcFightNightNumber = regexp.MustCompile(`(?i)^UFC\s*:?\s*Fight\s+Night\s*:?\s*(\d{1,3})\b`)
	ufcFightNight       = regexp.MustCompile(`(?i)^UFC\s*:?\s*Fight\s+Night\b`)
	ufcNumber           = regexp.MustCompile(`(?i)^UFC\s*:?\s*(\d{1,3})\b`)
	ufcOnNetwork        = regexp.MustCompile(`(?i)^UFC\s+on\s+(ESPN|ABC|FOX)\b`)
	ufcNamedCard        = regexp.MustCompile(`(?i)^UFC\s+([A-Za-z][^:]*?)\s*(?::.*)?$`)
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
	if m := ufcOnNetwork.FindStringSubmatch(title); m != nil {
		f := fightersInTitle.FindStringSubmatch(title)
		if f == nil {
			return fightCard{}, false
		}
		a, b := lastWord(f[1]), lastWord(f[2])
		return fightCard{fightNight: true, network: strings.ToLower(m[1]), surnames: []string{a, b}}, a != "" && b != ""
	}
	if m := ufcNumber.FindStringSubmatch(title); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fightCard{number: n}, n > 0
	}
	if m := ufcNamedCard.FindStringSubmatch(title); m != nil {
		words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(foldAccents(m[1]))))
		if len(words) >= 2 && len(words) <= 5 {
			return fightCard{named: words}, true
		}
	}
	return fightCard{}, false
}

// fighterSuffix is a trailing word that is not the surname: "Rosas Jr.",
// "Rountree Jr." and the rematch number in "Van vs. Pantoja 2".
var fighterSuffix = regexp.MustCompile(`^(?:jr|sr|ii|iii|iv|\d+)$`)

// lastWord is the fighter's surname as uploads spell it: lower case without
// accents (Procházka, Medić and Dvořák become prochazka, medic and dvorak).
func lastWord(text string) string {
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(foldAccents(text))))
	for len(words) > 1 && fighterSuffix.MatchString(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	if len(words) == 0 {
		return ""
	}
	return words[len(words)-1]
}

func foldAccents(text string) string {
	folded, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), text)
	if err != nil {
		return text
	}
	return folded
}

// query is the one free-text search for the card.
func (c fightCard) query() string {
	switch {
	case len(c.named) > 0:
		return "UFC " + strings.Join(c.named, " ")
	case c.fightNight && c.number > 0:
		return "UFC Fight Night " + strconv.Itoa(c.number)
	case c.network != "":
		return "UFC " + strings.Join(c.surnames, " ")
	case c.fightNight:
		return "UFC Fight Night " + strings.Join(c.surnames, " ")
	default:
		return "UFC " + strconv.Itoa(c.number)
	}
}

// matches accepts any part of the card (main card, prelims, early prelims);
// sportsEventExtra removes the shows around it.
func (c fightCard) matches(releaseTitle string) bool {
	words := strings.Fields(strings.ToLower(releases.SearchQueryTitle(foldAccents(releaseTitle))))
	if len(words) < 2 || words[0] != "ufc" {
		return false
	}
	if len(c.named) > 0 {
		if len(words) < 1+len(c.named) {
			return false
		}
		for i, word := range c.named {
			if words[1+i] != word {
				return false
			}
		}
		return true
	}
	fightNight := len(words) >= 3 && words[1] == "fight" && words[2] == "night"
	if c.network != "" && len(words) >= 3 && words[1] == "on" && words[2] == c.network {
		fightNight = true
	}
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
