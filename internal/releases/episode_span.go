package releases

import (
	"regexp"
	"strconv"
	"strings"
)

// EpisodeSpan is what a name such as S09E01E02, S10E17-E18 or S01E01-13 says
// about the episodes in the upload.
type EpisodeSpan struct {
	Season, First, Last int
	// listed is set when the episodes are named one by one (E01E02, E01+E02)
	// instead of as a range.
	listed []int
	// dashed is set when a dash joins two of them.
	dashed bool
	// bare is a range whose end has no E of its own (S04E19-20).
	bare bool
	// start is where the season token begins in the name.
	start int
}

var (
	spanFirst = regexp.MustCompile(`(?i)S(\d{1,3})[ ._\-]?E(\d{1,3})`)
	// spanNext is one more episode: glued (E02), separated by a dot or a
	// space (.E02), or joined by a dash or plus (-E02, + E02, -S01E02).
	spanNext = regexp.MustCompile(`(?i)^([ ._]*[\-+][ ._]*|[ ._]?)(?:S(\d{1,3}))?E(\d{1,3})`)
	spanBare = regexp.MustCompile(`^-(\d{1,3})`)
	// spanClock is what follows a clock time: "24 S01E01-12-00.A.M".
	spanClock = regexp.MustCompile(`^[\-.:]\d{2}(?:[^0-9]|$)`)
)

// maxBareSpan keeps an episode title that starts with a number from reading as
// a range: S17E01-100.Years and S04E01-30.Days are one episode each.
const maxBareSpan = 26

// ParseEpisodeSpan reads the first episode token of title and reports whether
// it covers more than one episode of one season.
func ParseEpisodeSpan(title string) (EpisodeSpan, bool) {
	at := spanFirst.FindStringSubmatchIndex(title)
	if at == nil {
		return EpisodeSpan{}, false
	}
	span := EpisodeSpan{start: at[0]}
	span.Season, _ = strconv.Atoi(title[at[2]:at[3]])
	span.First, _ = strconv.Atoi(title[at[4]:at[5]])
	span.Last, span.listed = span.First, []int{span.First}
	rest := title[at[1]:]
	ranged := false
	for {
		next := spanNext.FindStringSubmatch(rest)
		if next == nil {
			break
		}
		number, _ := strconv.Atoi(next[3])
		// Cartoon halves may be named out of order (S03E25E23), but a range
		// only counts upwards.
		if span.Covers(number) || next[1] != "" && number < span.Last || next[2] != "" && !sameNumber(next[2], span.Season) {
			break
		}
		if strings.Trim(next[1], " _.") == "" && next[1] != "" && number != span.Last+1 {
			// "s05e20.e603" is a production number, not a second episode.
			break
		}
		dash := strings.Contains(next[1], "-")
		span.dashed = span.dashed || dash
		ranged = ranged || dash && number > span.Last+1
		span.First, span.Last = min(span.First, number), max(span.Last, number)
		span.listed = append(span.listed, number)
		rest = rest[len(next[0]):]
	}
	if len(span.listed) == 1 {
		bare := spanBare.FindStringSubmatch(rest)
		if bare == nil || at[5]-at[4] > 1 && len(bare[1]) != at[5]-at[4] {
			return EpisodeSpan{}, false
		}
		number, _ := strconv.Atoi(bare[1])
		if number <= span.First || number-span.First > maxBareSpan {
			return EpisodeSpan{}, false
		}
		rest = rest[len(bare[0]):]
		if number > span.First+1 && startsEpisodeTitle(rest) {
			return EpisodeSpan{}, false
		}
		span.Last, span.bare, span.dashed, ranged = number, true, true, true
		// S01E01-02-03 names every episode.
		for bare = spanBare.FindStringSubmatch(rest); bare != nil && sameNumber(bare[1], span.Last+1); bare = spanBare.FindStringSubmatch(rest) {
			rest = rest[len(bare[0]):]
			span.Last++
		}
		if spanClock.MatchString(rest) {
			return EpisodeSpan{}, false
		}
	}
	if rest != "" && isNameLetter(rest[0]) {
		return EpisodeSpan{}, false
	}
	if ranged {
		span.listed = nil
	}
	return span, true
}

// startsEpisodeTitle reports that a word of an episode's title follows, and
// not a tag: "S04E04-30.Days.Without.1080p" is episode 4, "S01E01-13.GERMAN.DL"
// is thirteen episodes.
func startsEpisodeTitle(rest string) bool {
	words := strings.Fields(normalizedTitleWords(rest))
	if len(words) == 0 || rest[0] == '-' {
		return false
	}
	return words[0][0] > '9' && (!neutralMovieWords[words[0]] || titleArticle[words[0]])
}

var titleArticle = wordSet(`a the movie film special final`)

func sameNumber(text string, number int) bool {
	value, err := strconv.Atoi(text)
	return err == nil && value == number
}

func isNameLetter(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80
}

// Covers reports whether episode is one of the named episodes.
func (span EpisodeSpan) Covers(episode int) bool {
	if span.listed == nil {
		return episode >= span.First && episode <= span.Last
	}
	for _, listed := range span.listed {
		if listed == episode {
			return true
		}
	}
	return false
}

// Playable reports whether the player can open episode from this upload. Two
// episodes written S04E19-20 are one file, and only the first number can be
// looked up in its name; a longer range is a pack of single files.
func (span EpisodeSpan) Playable(episode int) bool {
	return span.Covers(episode) && (!span.bare || span.Last > span.First+1 || episode == span.First)
}

// Prefix is the part of title before the season token.
func (span EpisodeSpan) Prefix(title string) string { return title[:span.start] }

// partial reports a span that cannot be a whole season: named episodes or a
// range that does not start at the first episode (S07E09-E11).
func (span EpisodeSpan) partial() bool { return span.First > 1 || span.glued() }

// glued is E01E02 or E01+E02; S01E01-E02 may still be a two-episode season.
func (span EpisodeSpan) glued() bool { return span.listed != nil && !span.dashed }

var seasonExtras = regexp.MustCompile(`(?i)(?:^|[ ._\-])S\d{1,3}[ ._\-]+(?:extras?|bonus|featurettes?|special[ ._\-]features)(?:$|[ ._\-])`)

// SeasonExtras reports the bonus material of a season (Show.S02.EXTRAS): it
// holds none of the season's episodes.
func SeasonExtras(title string) bool { return seasonExtras.MatchString(title) }
