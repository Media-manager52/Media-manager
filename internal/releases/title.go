package releases

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Episode tokens accept one separator between season and episode ("S01.E02",
// "S01 E02", "S07_E02"), which many uploads use; without it such a single
// episode read as a season pack.
var (
	dynamicRangeDolbyVision = regexp.MustCompile(`(?i)(?:^|[ ._\-\[(])(?:dolby[ ._\-]?vision|dovi|dv)(?:$|[ ._\-\])])`)
	dynamicRangeHDR10Plus   = regexp.MustCompile(`(?i)(?:^|[ ._\-\[(])hdr10(?:\+|p|[ ._\-]?plus)(?:$|[ ._\-\])])`)
	dynamicRangeHDR         = regexp.MustCompile(`(?i)(?:^|[ ._\-\[(])hdr(?:10)?(?:$|[ ._\-\])])`)
	resolutionPixel         = regexp.MustCompile(`(?i)(?:^|[ ._\-])(2160p|1080p|720p|576p|480p)(?:$|[ ._\-])`)
	resolutionAlias         = regexp.MustCompile(`(?i)(?:^|[ ._\-])(4k|uhd)(?:$|[ ._\-])`)
	resolutionSize          = regexp.MustCompile(`(?i)^\s*(\d{3,4})\s*[x×]\s*(\d{3,4})(?:\s|$)`)
	seasonToken             = regexp.MustCompile(`(?i)(?:^|[ ._\-])S(\d{1,3})(?:$|[ ._\-]|E)`)
	av1CodecToken           = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])av1(?:[^a-z0-9]|$)`)
	hevcCodecToken          = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:x265|h\.?265|hevc)(?:[^a-z0-9]|$)`)
	avcCodecToken           = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:x264|h\.?264|avc)(?:[^a-z0-9]|$)`)
	episodeToken            = regexp.MustCompile(`(?i)S\d{1,3}[ ._\-]?E\d{1,3}`)
	episodeNumber           = regexp.MustCompile(`(?i)S\d{1,3}[ ._\-]?E(\d{1,3})`)
	titleSeparator          = regexp.MustCompile(`[^\pL\pN]+`)
	audioTrueHD             = regexp.MustCompile(`(?i)(?:^|[ ._\-])true[ ._\-]?hd(?:$|[ ._\-])`)
	audioDTSHDMA            = regexp.MustCompile(`(?i)(?:^|[ ._\-])dts[ ._\-]?hd[ ._\-]?(?:ma|master[ ._\-]?audio)(?:$|[ ._\-])`)
	audioDTSHD              = regexp.MustCompile(`(?i)(?:^|[ ._\-])dts[ ._\-]?hd(?:$|[ ._\-])`)
	audioDTSX               = regexp.MustCompile(`(?i)(?:^|[ ._\-])dts[ ._\-]?x(?:$|[ ._\-])`)
	audioEAC3               = regexp.MustCompile(`(?i)(?:^|[ ._\-])(?:e[ ._\-]?ac[ ._\-]?3|ddp(?:\d|$|[ ._\-])|dd\+)(?:$|[ ._\-])`)
	audioAC3                = regexp.MustCompile(`(?i)(?:^|[ ._\-])(?:ac[ ._\-]?3|dd(?:\d|$|[ ._\-]))(?:$|[ ._\-])`)
	audioDTS                = regexp.MustCompile(`(?i)(?:^|[ ._\-])dts(?:$|[ ._\-])`)
	audioFLAC               = regexp.MustCompile(`(?i)(?:^|[ ._\-])flac(?:$|[ ._\-])`)
	audioLPCM               = regexp.MustCompile(`(?i)(?:^|[ ._\-])(?:lpcm|pcm)(?:$|[ ._\-])`)
	audioOpus               = regexp.MustCompile(`(?i)(?:^|[ ._\-])opus(?:$|[ ._\-])`)
	audioAAC                = regexp.MustCompile(`(?i)(?:^|[ ._\-])aac(?:\d|$|[ ._\-])`)
	audioMP3                = regexp.MustCompile(`(?i)(?:^|[ ._\-])mp3(?:$|[ ._\-])`)
	audioAtmos              = regexp.MustCompile(`(?i)(?:^|[ ._\-])atmos(?:$|[ ._\-])`)
	danishSubs              = regexp.MustCompile(`(?i)(?:^|[ ._\-])(?:da|dan|danish|dansk|dk)[ ._\-]?(?:subs?|subtitles?|undertekst(?:er)?)(?:$|[ ._\-])`)
	// Explicit Danish-audio markers only (DKaudio, DANISH.DUB, Dansk.Tale). A
	// bare DANISH can describe the origin or a subtitle set and stays unknown.
	// A bare DANISH/DANSK token conventionally names the audio language of a
	// release. It is only a hint: it counts for profiles that require Danish
	// audio, never as subtitle evidence.
	danishLanguageToken = regexp.MustCompile(`(?i)(?:^|[ ._\-\[(])(?:danish|dansk)(?:$|[ ._\-\])])`)
	subtitledToken      = regexp.MustCompile(`(?i)(?:^|[ ._\-])(?:subbed|subs?|subtitled|subtitles?)(?:$|[ ._\-])`)
	danishAudio         = regexp.MustCompile(`(?i)(?:^|[ ._\-\[(])(?:da|dan|danish|dansk|dk)[ ._\-]?(?:audio|dub(?:bed)?|tale|lyd)(?:$|[ ._\-\])])`)
)

// CanonicalResolution normalizes only explicit, reliable release resolution
// values. The original provider field remains untouched as evidence.
func CanonicalResolution(value string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	switch trimmed {
	case "4k", "uhd", "2160", "2160p":
		return "2160p", true
	case "1080", "1080p":
		return "1080p", true
	case "720", "720p":
		return "720p", true
	case "576", "576p":
		return "576p", true
	case "480", "480p":
		return "480p", true
	}
	match := resolutionSize.FindStringSubmatch(trimmed)
	if len(match) != 3 {
		return "", false
	}
	width, err := strconv.Atoi(match[1])
	if err != nil {
		return "", false
	}
	height, err := strconv.Atoi(match[2])
	if err != nil {
		return "", false
	}
	// A frame is in a class when it fills that class's width (cinema crops
	// such as 1920x800 or 3840x1600 keep the full width) or its height with
	// at least the narrowest common width for that height (1440x1080).
	classes := []struct {
		name                 string
		fullWidth, height    int
		minimumWidthAtHeight int
	}{
		{"2160p", 3800, 2160, 3840},
		{"1080p", 1900, 1080, 1440},
		{"720p", 1270, 720, 960},
		{"576p", 0, 576, 704},
		{"480p", 0, 480, 640},
	}
	for _, class := range classes {
		if class.fullWidth > 0 && width >= class.fullWidth && width <= class.fullWidth*21/20+100 {
			return class.name, true
		}
		if height == class.height && width >= class.minimumWidthAtHeight {
			return class.name, true
		}
	}
	return "", false
}

// TitleMatches reports whether a release title begins with the requested
// canonical title. The requested title is compared in each of its release
// spellings (literal, scene digraph transliteration such as Forræder ->
// Forraeder, and single-letter folding such as Hjørring -> Hjorring), so a
// Danish title matches its scene release name. Only spelling is broadened:
// the release must still start with the whole requested title.
func TitleMatches(releaseTitle, requestedTitle string) bool {
	release := normalizedTitleWords(releaseTitle)
	for _, spelling := range TitleSpellings(requestedTitle) {
		requested := normalizedTitleWords(spelling)
		if requested != "" && (release == requested || strings.HasPrefix(release, requested+" ")) {
			return true
		}
	}
	return false
}

// DanishTaggedSeriesRelease reports whether a release name is the whole
// requested title, directly followed by its season, episode or date token, and
// states a Danish language in the name. It is series-identity evidence for
// indexers that send no series ID; language is still measured on the file.
func DanishTaggedSeriesRelease(releaseTitle, requestedTitle string) bool {
	if !danishLanguageToken.MatchString(releaseTitle) && !danishSubs.MatchString(releaseTitle) && !danishAudio.MatchString(releaseTitle) {
		return false
	}
	release := normalizedTitleWords(releaseTitle)
	for _, spelling := range TitleSpellings(requestedTitle) {
		requested := normalizedTitleWords(spelling)
		if rest, found := strings.CutPrefix(release, requested+" "); requested != "" && found && seasonTokenFirst.MatchString(rest) {
			return true
		}
	}
	return false
}

var seasonTokenFirst = regexp.MustCompile(`^(?:s\d{1,4}(?:e\d{1,4})?|\d{4} \d{2} \d{2})(?: |$)`)

// MultiEpisodeRelease reports whether title names a few episodes of a season
// rather than one episode or a whole season: joined episodes (S03E20E21) or a
// range that does not start at the first episode (S07E09-E11). No acquisition
// rule accepts that scope, so an older approval of such a title is out of date.
func MultiEpisodeRelease(title string) bool {
	span, ok := ParseEpisodeSpan(title)
	return ok && span.partial()
}

// RangeEndsBeforeEpisode reports whether a name's episode range stops before
// lastEpisode, the season's last known episode. S01E01-E02 is a whole season
// only when the season has two episodes, which the name alone cannot say. It
// is false when the last episode is unknown, so an unknown season keeps today's
// reading.
func RangeEndsBeforeEpisode(title string, lastEpisode int) bool {
	span, ok := ParseEpisodeSpan(title)
	return ok && span.Last < lastEpisode
}

// NarrowPartialSeasonRange corrects a season_pack scope that was only inferred
// from the name when the range stops before lastEpisode. A scope the provider
// stated is left alone.
func NarrowPartialSeasonRange(observation Observation, lastEpisode int) Observation {
	if !RangeEndsBeforeEpisode(observation.Title, lastEpisode) {
		return observation
	}
	facts := append([]Fact(nil), observation.Facts...)
	for index, fact := range facts {
		if fact.Name == "release_scope" && fact.State == FactInferred && len(fact.Values) == 1 && fact.Values[0] == "season_pack" {
			fact.Values = []string{"multi_episode"}
			facts[index] = fact
		}
	}
	observation.Facts = facts
	return observation
}

func normalizedTitleWords(title string) string {
	// Some indexers escape names once or twice ("Law &amp;amp; Order").
	title = norm.NFC.String(html.UnescapeString(html.UnescapeString(title)))
	title = titleApostrophes.Replace(strings.ToLower(title))
	return strings.Join(strings.Fields(titleSeparator.ReplaceAllString(title, " ")), " ")
}

var (
	// titleApostrophes are dropped rather than split: scene names write
	// "Don't" as "Dont".
	titleApostrophes = strings.NewReplacer("'", "", "’", "", "‘", "", "`", "")
	// titleDigraphs is the scene transliteration of letters release names
	// cannot carry (Danish, Norwegian, Swedish, German).
	titleDigraphs = strings.NewReplacer("æ", "ae", "ø", "oe", "å", "aa", "ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss",
		"Æ", "Ae", "Ø", "Oe", "Å", "Aa", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue")
	// titleFolds drops the diacritic instead.
	titleFolds = strings.NewReplacer("æ", "ae", "ø", "o", "å", "a", "ä", "a", "ö", "o", "ü", "u", "ß", "ss",
		"é", "e", "è", "e", "ê", "e", "ë", "e", "á", "a", "à", "a", "â", "a", "í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "ú", "u", "ù", "u", "û", "u", "ñ", "n", "ç", "c",
		"Æ", "Ae", "Ø", "O", "Å", "A", "Ä", "A", "Ö", "O", "Ü", "U", "É", "E",
		"ł", "l", "Ł", "L", "đ", "d", "Đ", "D", "ð", "d", "Ð", "D", "þ", "th", "Þ", "Th", "œ", "oe", "Œ", "Oe", "ı", "i")
)

// foldTitle drops every accent of a Latin letter: the listed ones above, and
// the rest (ō, ş, č, capital accents) by taking the letter apart. Marks in
// other scripts are part of the letter and stay.
func foldTitle(title string) string {
	folded := titleFolds.Replace(norm.NFC.String(title))
	if isASCII(folded) {
		return folded
	}
	var out strings.Builder
	latin := false
	for _, letter := range norm.NFD.String(folded) {
		if unicode.Is(unicode.Mn, letter) {
			if latin {
				continue
			}
		} else {
			latin = unicode.Is(unicode.Latin, letter)
		}
		out.WriteRune(letter)
	}
	return norm.NFC.String(out.String())
}

func isASCII(text string) bool {
	for i := range len(text) {
		if text[i] >= 0x80 {
			return false
		}
	}
	return true
}

var initials = regexp.MustCompile(`(?:\pL\.){2,}`)

// joinInitials writes an abbreviation without its dots, as many uploads do:
// S.W.A.T. -> SWAT, R.I.P.D. 2 -> RIPD 2, L.A. Confidential -> LA Confidential.
func joinInitials(title string) string {
	var out strings.Builder
	last := 0
	for _, at := range initials.FindAllStringIndex(title, -1) {
		before, _ := utf8.DecodeLastRuneInString(title[:at[0]])
		if at[0] > 0 && (unicode.IsLetter(before) || unicode.IsDigit(before)) {
			continue
		}
		end := at[1]
		// The last letter may lack its dot (S.W.A.T); a whole word after the
		// dots stays its own word.
		letter, size := utf8.DecodeRuneInString(title[end:])
		after, _ := utf8.DecodeRuneInString(title[end+size:])
		final := unicode.IsLetter(letter) && (end+size == len(title) || !unicode.IsLetter(after) && !unicode.IsDigit(after))
		out.WriteString(title[last:at[0]])
		out.WriteString(strings.ReplaceAll(title[at[0]:end], ".", ""))
		if final {
			out.WriteString(title[end : end+size])
			end += size
		} else {
			out.WriteByte(' ')
		}
		last = end
	}
	return out.String() + title[last:]
}

// TitleSpellings returns the distinct spellings a release may use for a
// title: literal, scene digraph transliteration, single-letter folding, "&"
// written as "and" or Danish "og", and abbreviations without their dots.
func TitleSpellings(title string) []string {
	title = norm.NFC.String(title)
	base := []string{title, foldTitle(titleDigraphs.Replace(title)), foldTitle(title)}
	if joined := joinInitials(title); joined != title {
		base = append(base, joined, foldTitle(joined))
	}
	result := make([]string, 0, 8)
	seen := map[string]bool{}
	for _, spelling := range base {
		for _, variant := range []string{spelling, strings.ReplaceAll(spelling, "&", " and "), strings.ReplaceAll(spelling, "&", " og ")} {
			key := normalizedTitleWords(variant)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			result = append(result, variant)
		}
	}
	return result
}

// SearchQueryTitle renders a title as indexer query text in scene spelling:
// Nordic letters transliterated (æ -> ae, ø -> oe, å -> aa), other
// diacritics folded, apostrophes dropped, and punctuation collapsed to
// spaces, so "Forræder: Under kutten" is sent as "Forraeder Under kutten".
func SearchQueryTitle(title string) string {
	folded := foldTitle(titleDigraphs.Replace(titleApostrophes.Replace(norm.NFC.String(title))))
	return strings.Join(strings.Fields(titleSeparator.ReplaceAllString(folded, " ")), " ")
}

// FoldedSearchQueryTitle renders a title as indexer query text with single-
// letter folding (ø -> o, å -> a, ä -> a, ö -> o, ü -> u) instead of digraphs,
// matching uploads such as "Sondergaard" or "Hjorring" that fold letters to
// one ASCII character.
func FoldedSearchQueryTitle(title string) string {
	folded := foldTitle(titleApostrophes.Replace(title))
	return strings.Join(strings.Fields(titleSeparator.ReplaceAllString(folded, " ")), " ")
}

func TitleContainsYear(releaseTitle string, year uint16) bool {
	if year == 0 {
		return false
	}
	tokens := strings.Fields(titleSeparator.ReplaceAllString(releaseTitle, " "))
	wanted := strconv.Itoa(int(year))
	for _, token := range tokens {
		if token == wanted {
			return true
		}
	}
	return false
}

// InferTitleFacts adds visibly inferred facts without replacing provider
// observations. Contradictions remain conflicting and can never silently pass
// a hard requirement.
func InferTitleFacts(observation Observation, observedAt time.Time) Observation {
	inferred := []Fact{}
	if match := resolutionPixel.FindStringSubmatch(observation.Title); len(match) == 2 {
		if resolution, reliable := CanonicalResolution(match[1]); reliable {
			inferred = append(inferred, Fact{Name: "resolution", Values: []string{resolution}, State: FactInferred, ObservedAt: observedAt.UTC()})
		}
	} else if match := resolutionAlias.FindStringSubmatch(observation.Title); len(match) == 2 {
		// Marketing aliases such as "4K Remaster" can accompany an explicit
		// 1080p encode, so an explicit pixel height always wins.
		if resolution, reliable := CanonicalResolution(match[1]); reliable {
			inferred = append(inferred, Fact{Name: "resolution", Values: []string{resolution}, State: FactInferred, ObservedAt: observedAt.UTC()})
		}
	}
	lower := strings.ToLower(observation.Title)
	if match := seasonToken.FindStringSubmatch(observation.Title); len(match) == 2 {
		if season, err := strconv.Atoi(match[1]); err == nil {
			inferred = append(inferred, Fact{Name: "season_number", Values: []string{strconv.Itoa(season)}, State: FactInferred, ObservedAt: observedAt.UTC()})
		}
	}
	for _, source := range []struct{ token, value string }{{"remux", "remux"}, {"blu-ray", "bluray"}, {"bluray", "bluray"}, {"web-dl", "webdl"}, {"webdl", "webdl"}, {"webrip", "webrip"}, {"hdtv", "hdtv"}} {
		if strings.Contains(lower, source.token) {
			inferred = append(inferred, Fact{Name: "source", Values: []string{source.value}, State: FactInferred, ObservedAt: observedAt.UTC()})
			break
		}
	}
	switch {
	case av1CodecToken.MatchString(lower):
		inferred = append(inferred, Fact{Name: "video_codec", Values: []string{"av1"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	case hevcCodecToken.MatchString(lower):
		inferred = append(inferred, Fact{Name: "video_codec", Values: []string{"hevc"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	case avcCodecToken.MatchString(lower):
		inferred = append(inferred, Fact{Name: "video_codec", Values: []string{"avc"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	if audio := inferredAudioCodec(observation.Title); audio != "" {
		inferred = append(inferred, Fact{Name: "audio_codec", Values: []string{audio}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	// Only explicit subtitle markers are positive pre-download evidence. A
	// standalone language or broad labels such as NORDIC/MULTISUBS remain
	// unknown because they can describe audio, origin, or an unspecified set.
	if danishSubs.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "subtitle_languages", Values: []string{"da"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	if danishAudio.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "audio_languages", Values: []string{"da"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	} else if danishLanguageToken.MatchString(observation.Title) && !danishSubs.MatchString(observation.Title) && !subtitledToken.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "audio_language_hints", Values: []string{"da"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	// Whole tokens only: "HDRip" is an SD rip, not HDR, and "DV" counts
	// between dots as well as spaces.
	if dynamicRangeDolbyVision.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "dynamic_range", Values: []string{"dolby_vision"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	} else if dynamicRangeHDR10Plus.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "dynamic_range", Values: []string{"hdr10plus"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	} else if dynamicRangeHDR.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "dynamic_range", Values: []string{"hdr"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	if span, ranged := ParseEpisodeSpan(observation.Title); ranged {
		scope := "season_pack"
		if span.partial() {
			scope = "multi_episode"
		}
		inferred = append(inferred, Fact{Name: "release_scope", Values: []string{scope}, State: FactInferred, ObservedAt: observedAt.UTC()})
	} else if episodeToken.MatchString(observation.Title) {
		inferred = append(inferred, Fact{Name: "release_scope", Values: []string{"episode"}, State: FactInferred, ObservedAt: observedAt.UTC()})
		// A single-episode release exposes an explicit episode number so an
		// airing-season episode workflow can require the exact released episode
		// instead of accepting an unrelated episode from the same season.
		if match := episodeNumber.FindStringSubmatch(observation.Title); len(match) == 2 {
			if number, err := strconv.Atoi(match[1]); err == nil && number > 0 {
				inferred = append(inferred, Fact{Name: "episode_number", Values: []string{strconv.Itoa(number)}, State: FactInferred, ObservedAt: observedAt.UTC()})
			}
		}
	} else if SeasonExtras(observation.Title) {
		inferred = append(inferred, Fact{Name: "release_scope", Values: []string{"extras"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	} else if seasonToken.MatchString(observation.Title) || strings.Contains(lower, "complete season") || strings.Contains(lower, "season complete") {
		inferred = append(inferred, Fact{Name: "release_scope", Values: []string{"season_pack"}, State: FactInferred, ObservedAt: observedAt.UTC()})
	}
	for _, fact := range inferred {
		observation.Facts = mergeFact(observation.Facts, fact)
	}
	return observation
}

func inferredAudioCodec(title string) string {
	atmos := audioAtmos.MatchString(title)
	switch {
	case audioTrueHD.MatchString(title) && atmos:
		return "truehd_atmos"
	case audioDTSX.MatchString(title):
		return "dts_x"
	case audioTrueHD.MatchString(title):
		return "truehd"
	case audioDTSHDMA.MatchString(title):
		return "dts_hd_ma"
	case audioDTSHD.MatchString(title):
		return "dts_hd"
	case audioFLAC.MatchString(title):
		return "flac"
	case audioLPCM.MatchString(title):
		return "lpcm"
	case audioEAC3.MatchString(title) && atmos:
		return "eac3_atmos"
	case audioEAC3.MatchString(title):
		return "eac3"
	case audioDTS.MatchString(title):
		return "dts"
	case audioAC3.MatchString(title):
		return "ac3"
	case audioOpus.MatchString(title):
		return "opus"
	case audioAAC.MatchString(title):
		return "aac"
	case audioMP3.MatchString(title):
		return "mp3"
	default:
		return ""
	}
}

func mergeFact(facts []Fact, incoming Fact) []Fact {
	for index := range facts {
		if normalize(facts[index].Name) != normalize(incoming.Name) {
			continue
		}
		if intersectsFold(facts[index].Values, incoming.Values) {
			return facts
		}
		facts[index].Values = append(facts[index].Values, incoming.Values...)
		facts[index].State = FactConflicting
		return facts
	}
	return append(facts, incoming)
}
