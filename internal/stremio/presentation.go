package stremio

import (
	"regexp"
	"sort"
	"strings"
)

var atmosTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])atmos(?:[.\s_-]|$)`)

// Stream cards in Nuvio show `name` as the bold title, the addon name on its
// own and `title` as the body. Keep picture, audio, subtitle evidence and
// provider in a consistent order. Full filenames and sizes belong in
// behaviorHints, where clients can show them without repeating the body.

func displayQuality(resolution string) string {
	switch strings.ToLower(strings.TrimSpace(resolution)) {
	case "2160p", "4k", "uhd":
		return "4K"
	case "":
		return ""
	}
	return resolution
}

// dynamicRangeLabel returns one short label; Dolby Vision releases nearly
// always carry an HDR10 base layer, so showing both is noise.
func dynamicRangeLabel(r usenetRelease) string {
	switch {
	case hasDolbyVision(r):
		return "DV"
	case hasHDR10Plus(r):
		return "HDR10+"
	case hasHDR(r):
		return "HDR"
	case hasHLG(r):
		return "HLG"
	}
	return ""
}

func joinNonEmpty(sep string, values ...string) string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, sep)
}

var (
	// The language part of a release name comes after the title, so only
	// look after the year, resolution or season tag ("The.English.Patient"
	// is a title, not an audio track).
	releaseTagStart = regexp.MustCompile(`(?i)(?:^|[.\s_(\[-])(?:(?:19|20)[0-9]{2}|[0-9]{3,4}[pi]|S[0-9]{1,3}(?:E[0-9]{1,4})?)(?:[.\s_)\]-]|$)`)
	releaseTokenSep = regexp.MustCompile(`[.\s_()\[\]-]+`)
	titleLanguages  = map[string]string{
		"english": "en", "eng": "en", "german": "de", "deutsch": "de", "ger": "de", "deu": "de", "french": "fr", "fre": "fr", "fra": "fr",
		"truefrench": "fr", "vff": "fr", "spanish": "es", "spa": "es", "castellano": "es", "italian": "it", "ita": "it",
		"portuguese": "pt", "por": "pt", "czech": "cs", "cze": "cs", "hungarian": "hu", "hun": "hu", "polish": "pl",
		"pol": "pl", "russian": "ru", "rus": "ru", "thai": "th", "tha": "th", "turkish": "tr", "tur": "tr",
		"japanese": "ja", "jpn": "ja", "korean": "ko", "kor": "ko", "swedish": "sv", "swe": "sv", "norwegian": "no",
		"finnish": "fi", "dutch": "nl", "nld": "nl", "flemish": "nl", "hindi": "hi", "chinese": "zh", "mandarin": "zh",
		"cantonese": "zh", "arabic": "ar", "icelandic": "is", "vfq": "fr", "vfi": "fr", "lektor": "pl", "pldub": "pl", "tamil": "ta", "telugu": "te", "ukrainian": "uk", "ukr": "uk", "latino": "es", "hebrew": "he", "hebdub": "he",
	}
)

var danishLanguageNames = map[string]string{
	"Afrikaans": "afrikaans", "Albanian": "albansk", "Arabic": "arabisk", "Bengali": "bengali", "Bosnian": "bosnisk",
	"Bulgarian": "bulgarsk", "Catalan": "catalansk", "Chinese": "kinesisk", "Croatian": "kroatisk", "Czech": "tjekkisk",
	"Danish": "dansk", "Dutch": "hollandsk", "English": "engelsk", "Estonian": "estisk", "Finnish": "finsk",
	"French": "fransk", "German": "tysk", "Greek": "græsk", "Hebrew": "hebraisk", "Hindi": "hindi",
	"Hungarian": "ungarsk", "Icelandic": "islandsk", "Indonesian": "indonesisk", "Italian": "italiensk",
	"Japanese": "japansk", "Korean": "koreansk", "Latvian": "lettisk", "Lithuanian": "litauisk",
	"Macedonian": "makedonsk", "Malay": "malajisk", "Norwegian": "norsk", "Persian": "persisk", "Polish": "polsk",
	"Portuguese": "portugisisk", "Romanian": "rumænsk", "Russian": "russisk", "Serbian": "serbisk",
	"Slovak": "slovakisk", "Slovenian": "slovensk", "Spanish": "spansk", "Swedish": "svensk", "Tamil": "tamilsk", "Telugu": "telugu", "Thai": "thai",
	"Turkish": "tyrkisk", "Ukrainian": "ukrainsk", "Vietnamese": "vietnamesisk", "None": "ingen",
}

func cleanIndexerName(indexer string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(indexer), "{DK}"))
}

// danishDubTag marks a Danish voice track. NORDiC and DANiSH on their own
// are left to Media Manager's language facts: Nordic uploads use them for
// subtitles as often as for audio.
var danishDubTag = regexp.MustCompile(`(?i)(?:^|[.\s_(\[-])(dkdub|dandub|dk[.\s_-]?dub(?:bed)?|danish[.\s_-]?dub(?:bed)?|dansk[.\s_-]?tale|dk[.\s_-]?tale|danske[.\s_-]stemmer)(?:[.\s_)\]-]|$)`)

func isDanishCode(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "da", "dan", "dansk", "danish", "da-dk":
		return true
	}
	return false
}

// hasDanishAudio is true when the indexer lists a Danish audio track or the
// release name says it is dubbed in Danish.
func hasDanishAudio(r usenetRelease) bool {
	if isMeasured(r) {
		// The file's own tracks were read: they decide, and a name tag never
		// does. Only when the tracks name no language does the indexer's
		// reported audio language count.
		if measured := r.values("audio_languages"); len(measured) > 0 {
			return hasDanish(measured)
		}
		return hasDanish(r.values("language"))
	}
	values := r.values("audio_languages")
	if len(values) == 0 {
		values = r.values("language")
	}
	for _, value := range values {
		for _, code := range strings.FieldsFunc(value, func(c rune) bool { return c == ',' || c == '/' || c == ';' || c == '|' }) {
			if isDanishCode(code) {
				return true
			}
		}
	}
	return danishDubTag.MatchString(r.Title)
}

const danishAudioBadge = "🇩🇰 Dansk tale"
const confirmedSpeech = danishAudioBadge + " ✓"

// Put Danish speech first and keep the heading on one line.
var (
	fightOrgTag     = regexp.MustCompile(`(?i)^(?:UFC|Bellator|PFL|ONE|BKFC|KSW|Cage[. _-]Warriors)[. _-]`)
	earlyPrelimsTag = regexp.MustCompile(`(?i)(?:^|[. _-])early[. _-]?prelim`)
	prelimsTag      = regexp.MustCompile(`(?i)(?:^|[. _-])prelim(?:s|inary|inaries)?(?:[. _-]|$)`)
)

// fightPart orders the parts of a fight card: the main card (0) first, then
// the prelims (1) and early prelims (2), which are uploaded as separate files.
func fightPart(title string) int {
	if !fightOrgTag.MatchString(title) {
		return 0
	}
	switch {
	case earlyPrelimsTag.MatchString(title):
		return 2
	case prelimsTag.MatchString(title):
		return 1
	}
	return 0
}

func fightPartLabel(title string) string {
	switch fightPart(title) {
	case 2:
		return "🥊 Early Prelims"
	case 1:
		return "🥊 Prelims"
	}
	return ""
}

// Stable ordering preserves quality and provider order within each language
// group. Apply this before caching the combined library/indexer stream list.
func (a *addon) orderProfileStreams(streams []map[string]any) {
	if !a.cfg.KidsMode {
		return
	}
	sort.SliceStable(streams, func(i, j int) bool {
		return speechRank(streams[i]) > speechRank(streams[j])
	})
}
