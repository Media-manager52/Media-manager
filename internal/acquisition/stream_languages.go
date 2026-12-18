package acquisition

import (
	"regexp"
	"strings"

	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/mediainfo"
)

var (
	// Commentary and audio description are extra tracks, never the
	// programme's spoken language.
	// "Director's Cut" names an edition, so directors only count together
	// with "comment"/"kommentar".
	extraAudioTitle = regexp.MustCompile(`(?i)comment|kommentar|descri|beskriv|synstolk|syntolk|tolkning|narrat|isolated|music only|score only|m&e|(?:^|[^a-z])(?:ad|dvs)(?:[^a-z]|$)`)
	forcedTitle     = regexp.MustCompile(`(?i)forced|tvungen|tvunget|tvungne|forcé|erzwungen|fremmedsprog|partial|(?:^|[^a-z])(?:foreign|signs|songs)(?:[^a-z]|$)`)
	hearingTitle    = regexp.MustCompile(`(?i)sdh|hearing|hørehæm|(?:^|[^a-z])(?:cc|hi)(?:[^a-z]|$)`)
	titleWord       = regexp.MustCompile(`[\p{L}]+`)
)

// trackLanguage is the track's language tag when it names a real language,
// else the first language named in its title ("Dansk", "English (SDH)").
// "und" (undetermined) and unknown codes give "".
//
// A title naming another language wins over "eng": Matroska reports a track
// without a language element as English, so a Danish dub muxed without one
// says "eng" while its title says "Dansk".
func trackLanguage(track mediainfo.Track) string {
	tagged := twoLetter(track.Language)
	if tagged != "" && tagged != "en" {
		return tagged
	}
	for _, word := range titleWord.FindAllString(track.Title, 4) {
		if code := twoLetter(word); code != "" && (len(word) > 3 || strings.EqualFold(word, "dk")) {
			return code
		}
	}
	return tagged
}

// twoLetter accepts only languages the language table knows: ISO 639-1
// codes, the common three-letter codes and English or native names.
func twoLetter(value string) string {
	code, ok := languages.Canonical(value)
	if !ok || !knownLanguages[code] {
		return ""
	}
	return code
}

// knownLanguages are the ISO 639-1 codes media tracks and subtitle files
// use. Other two-letter tokens in file names (hd, sd, us, cc) are not
// languages.
var knownLanguages = func() map[string]bool {
	known := map[string]bool{}
	for _, code := range strings.Fields(`af ar az be bg bn bs ca cs cy da de el en es et eu fa fi fil fo fr ga gl gu he hi hr hu hy id is it ja ka kk km kn ko ku lo lt lv mk ml mn mr ms my nb ne nl nn no pa pl ps pt ro ru si sk sl so sq sr sv sw ta te th tl tr uk ur uz vi zh zu`) {
		known[code] = true
	}
	return known
}()

func twoLetterCodes(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		if code := twoLetter(value); code != "" && !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}
