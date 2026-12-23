package stremio

import (
	"regexp"
	"strconv"
)

var (
	// episodeRange is a second episode right after the first: E01E02, E17-E18,
	// S01E01-S01E02, E11+E12, E26.E27, or the bare end of a range (E01-13).
	episodeRange = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]?E([0-9]{1,4})(?:([.\s_]*[-+][.\s_]*|[.\s_]?)(?:S[0-9]{1,3})?E([0-9]{1,4})|-([0-9]{1,3}))`)
	// episodeClock and episodeWord are what follows a number that belongs to
	// the episode's title: "S01E01-12-00.A.M", "S17E01-100.Years".
	episodeClock = regexp.MustCompile(`^[-.:][0-9]{2}(?:[^0-9]|$)`)
	episodeWord  = regexp.MustCompile(`(?i)^[.\s_]+(?:seconds?|minutes?|hours?|days?|nights?|weeks?|months?|years?|miles?|steps?|things?|ways|reasons|angry)(?:[.\s_-]|$)`)
	letterNext   = regexp.MustCompile(`^(?:[0-9A-DF-Za-df-z]|[Ee][^0-9])`)
)

// severalEpisodes reports a file or pack of two or more named episodes.
func severalEpisodes(title string) bool {
	at := episodeRange.FindStringSubmatchIndex(title)
	if at == nil {
		return false
	}
	number := func(group int) int {
		if at[2*group] < 0 {
			return 0
		}
		value, _ := strconv.Atoi(title[at[2*group]:at[2*group+1]])
		return value
	}
	first, rest := number(1), title[at[1]:]
	if letterNext.MatchString(rest) {
		return false
	}
	if at[6] >= 0 {
		// "s05e20.e603" is a production number.
		joined := title[at[4]:at[5]]
		spaced := joined == "." || joined == " " || joined == "_"
		return !spaced || number(3) == first+1
	}
	if width := at[3] - at[2]; width > 1 && at[9]-at[8] != width {
		// "S03E04-037" carries the anime's running number.
		return false
	}
	last := number(4)
	if last <= first || episodeClock.MatchString(rest) && last != first+1 {
		return false
	}
	if last == first+1 {
		return true
	}
	return !episodeWord.MatchString(rest)
}
