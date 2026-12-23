package stremio

import (
	"regexp"
	"slices"
	"strings"
)

// Which languages a release name states, and whether that makes it the wrong
// copy for this viewer.

var (
	resolutionToken = regexp.MustCompile(`^[0-9]{3,4}[pi]$`)
	seasonTokenTag  = regexp.MustCompile(`(?i)(?:^|[.\s_(\[-])S[0-9]{1,3}(?:[.\s_-]?E[0-9]{1,4})?`)
	// tagToken is a word that belongs to the technical part of a name, next to
	// the languages in tagTokens and titleLanguages.
	tagToken  = regexp.MustCompile(`^(?:[0-9]{1,2}|[0-9]{3,4}[pi]|[hx]?26[45]|(?:e?ac3|dts|ddp?|aac|truehd|flac|opus)[+0-9a-z]*|hdr.*|[0-9]{1,2}bit|v[0-9]|(?:19|20)[0-9]{2}|.*subs?|.*dub(?:bed|s)?)$`)
	tagTokens = tokenSet(`multi dual audio dl ml dubbed dub synced subbed sub subs subtitle subtitles subtitled danish dansk nordic norvid nortekst nl
		uncut unrated extended directors director cut dc theatrical remastered restored anniversary edition uncensored
		internal repack proper real rerip read nfo complete custom retail hybrid limited line md ld fs ws
		2160 1080 720 uhd 4k 3d hsbs sbs imax sdr dv dovi hlg atmos hd ma ma5 plus
		web webdl webrip hdtv pdtv dsr bluray blu ray bdrip brrip bd remux dvdrip dvd hevc avc xvid divx av1
		amzn nf dsnp hmax max hulu atvp pcok pmtp sksho skst itunes it cr
		anime doku untouched final vf vf2 vostfr vost subfrench ad hc webhd amazonhd netflixhd netflixuhd itunesuhd disneyhd
		en de fr es tr pl ru ita`)
	sourceTokens   = tokenSet("2160 1080 4k uhd web webdl webrip hdtv pdtv dsr bluray bdrip brrip dvdrip x264 x265 h264 h265 hevc xvid divx")
	subtitleTokens = tokenSet("sub subs subbed subtitle subtitles subtitled esub esubs")
)

func tokenSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

// languageTokens are the words of a release name that may state a language:
// what follows the year or season tag. In an episode's name the episode title
// comes first ("S01E05.The.German.Doctor.1080p"), so before the resolution
// only a language that stands among other tags counts ("German.DL.1080p").
func languageTokens(title string) []string {
	rest := title
	if loc := releaseTagStart.FindStringIndex(title); loc != nil {
		rest = title[loc[0]:]
	}
	tokens := releaseTokenSep.Split(strings.ToLower(rest), -1)
	if !seasonTokenTag.MatchString(title) {
		return tokens
	}
	resolution := slices.IndexFunc(tokens, resolutionToken.MatchString)
	if resolution < 0 {
		// An SD name goes from the episode's title to its source or codec.
		resolution = slices.IndexFunc(tokens, func(token string) bool { return sourceTokens[token] })
	}
	if resolution < 0 {
		return tokens
	}
	kept := make([]string, 0, len(tokens))
	for i := 0; i < resolution; i++ {
		if !isLanguageToken(tokens[i]) && !subtitleTokens[tokens[i]] || !isTagToken(tokens[i+1]) {
			continue
		}
		for ; i < resolution && isTagToken(tokens[i]); i++ {
			kept = append(kept, tokens[i])
		}
	}
	return append(kept, tokens[resolution:]...)
}

func isLanguageToken(token string) bool {
	return titleLanguages[token] != "" || token == "multi" || token == "dual"
}

func isTagToken(token string) bool {
	return tagTokens[token] || titleLanguages[token] != "" || tagToken.MatchString(token)
}

// titleAudioCodes reads audio languages from scene tags after the title.
//
// "GERMAN.DL" and "German.DTS.DL" (German scene "Dual Language") are the named
// language plus the original language, and "GERMAN.ML" is several; the "DL" of
// "WEB-DL" is not. Languages that belong to subtitles ("ENG.SUBS",
// "SUB.ITA.ENG") are left out.
func titleAudioCodes(title string) (codes []string, multi, dual, original bool) {
	tokens := languageTokens(title)
	previous := ""
	subtitleList := false
	for i, token := range tokens {
		subtitled := i+1 < len(tokens) && subtitleTokens[tokens[i+1]]
		code := titleLanguages[token]
		switch {
		case subtitleTokens[token]:
			// "SUB.ITA.ENG" lists its languages after the word; "ENG.SUBS.ITA"
			// already had one before it.
			subtitleList = titleLanguages[previous] == "" && previous != "multi"
		case code == "":
			subtitleList = false
		}
		switch token {
		case "multi":
			multi = multi || !subtitled
		case "dual":
			dual = true
		case "dl":
			original = original || len(codes) > 0 && previous != "web"
		case "ml":
			multi = multi || len(codes) > 0 && previous != "web"
		}
		if code != "" && !subtitled && !subtitleList {
			codes = append(codes, code)
		}
		previous = token
	}
	return codes, multi, dual, original
}

// sameLanguage folds the codes TMDB and indexers use for one language.
func sameLanguage(code string) string {
	code, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
	return foldLanguage(languageNames([]string{code}))
}

func foldLanguage(name string) string {
	switch name {
	case "Cn", "Yue", "Cmn":
		return "Chinese"
	case "Nn":
		return "Norwegian"
	default:
		return name
	}
}

// foreignDub reports a release whose only stated speech is a language that is
// neither Danish, English nor the title's own: a German or French dub. It is
// false when nothing is stated, when the name promises the original as well
// (DL, ML, MULTi, DUAL), and when the original language is unknown.
func foreignDub(r usenetRelease, originalLanguage string) bool {
	own := sameLanguage(originalLanguage)
	if own == "" || danishScore(r) > 0 || mayHaveDanishSpeech(r) || r.value("program_audio") == "unknown" {
		return false
	}
	spoken := r.values("audio_languages")
	if !isMeasured(r) {
		named, multi, dual, original := titleAudioCodes(r.Title)
		if multi || dual || original {
			return false
		}
		spoken = append(slices.Clone(spoken), named...)
		if len(spoken) == 0 {
			spoken = r.values("language")
		}
	}
	stated := false
	for _, value := range spoken {
		for _, code := range strings.FieldsFunc(value, func(c rune) bool { return c == ',' || c == '/' || c == ';' || c == '|' }) {
			language := sameLanguage(code)
			if language == "None" {
				continue
			}
			stated = true
			if danishLanguageNames[language] == "" || language == "Danish" || language == "English" || language == own {
				return false
			}
		}
	}
	return stated
}

// stereoTag is a 3D picture stored side by side or top and bottom. On a normal
// TV it shows as two squeezed pictures. SBS on its own is also a broadcaster.
var stereoTag = regexp.MustCompile(`(?i)(?:^|[.\s_(\[-])(?:3D|(?:H|HALF|F|FULL)[.\s_-]?SBS|(?:H|HALF|FULL)[.\s_-]?(?:OU|TAB))(?:[.\s_)\]-]|$)`)

// stereoPicture reports a 3D copy of a film that is not itself named "3D".
func stereoPicture(title, displayTitle string) bool {
	for _, found := range stereoTag.FindAllStringIndex(title, -1) {
		word := strings.ToLower(strings.Trim(title[found[0]:found[1]], ".-_ ()[]"))
		if word != "3d" {
			return true
		}
		before := strings.ToLower(title[:found[0]])
		if !strings.Contains(strings.ReplaceAll(strings.ToLower(displayTitle), "-", ""), "3d") && !strings.HasSuffix(before, "auro") {
			return true
		}
	}
	return false
}

// Copies that are only right when there is nothing else, worst last.
const (
	lastResortNone = iota
	lastResortForeign
	lastResortStereo
)

const (
	// onlyForeignSpeech begins the card text of a foreign dub ("Kun tysk
	// tale"), and stereoOnlyLabel marks a 3D copy.
	onlyForeignSpeech = "Kun "
	stereoOnlyLabel   = "3D-udgave, kræver 3D-tv"
)

var onlyForeignText = regexp.MustCompile(onlyForeignSpeech + `[^·\n]* tale`)

// unwantedCard reports the text of a card that no picture quality lifts: its
// place in the list is decided when the list is shown again for a device.
func unwantedCard(text string) bool {
	return strings.Contains(text, dolbyVisionOnlyLabel) || strings.Contains(text, stereoOnlyLabel) || onlyForeignText.MatchString(text)
}

func lastResort(r usenetRelease, displayTitle, originalLanguage string) int {
	switch {
	case stereoPicture(r.Title, displayTitle):
		return lastResortStereo
	case foreignDub(r, originalLanguage):
		return lastResortForeign
	}
	return lastResortNone
}

// sameSpeech reports that two names of one file size do not contradict each
// other about the language: "Film.GERMAN" and "Film.ENGLISH" are two files.
func sameSpeech(a, b streamEntry) bool {
	if a.release.lastResort != b.release.lastResort {
		return false
	}
	codesA, multiA, dualA, originalA := titleAudioCodes(a.release.Title)
	codesB, multiB, dualB, originalB := titleAudioCodes(b.release.Title)
	stated := func(codes []string, flags ...bool) bool { return len(codes) > 0 || slices.Contains(flags, true) }
	if !stated(codesA, multiA, dualA, originalA) || !stated(codesB, multiB, dualB, originalB) {
		return true
	}
	slices.Sort(codesA)
	slices.Sort(codesB)
	return slices.Equal(slices.Compact(codesA), slices.Compact(codesB)) && multiA == multiB && dualA == dualB && originalA == originalB
}

// cinemaCopy reports a film recorded in a cinema or leaked before release.
// The short words are only a tag after the year ("Cam.2018" is a film), never
// the release group at the end, and TC is also a theatrical cut on Blu-ray.
func cinemaCopy(title string) bool {
	if seasonTokenTag.MatchString(title) {
		// Episodes are not shown in cinemas: "S03E04.Cam.and.Mitchell".
		return false
	}
	if cinemaTag.MatchString(title) {
		return true
	}
	if loc := releaseTagStart.FindStringIndex(title); loc != nil {
		title = title[loc[0]:]
	}
	return shortCinemaTag.MatchString(title) || telecineTag.MatchString(title) && !retailSource.MatchString(title)
}

var (
	cinemaTag = regexp.MustCompile(`(?i)(?:^|[.\s_(\[-])(?:camrip|(?:hd|hq)[.\s_-]?(?:camrip|cam|tsrip|ts|tc)|tsrip|ts[.\s_-](?:ld|md|line)|telesync|tele-sync|telecine|` +
		`(?:dvd|bd|web|hd)[.\s_-]?scr|(?:dvd|bd|web|hd)screener|p(?:re)?dvd(?:rip)?)(?:[.\s_)\]-]|$)`)
	shortCinemaTag = regexp.MustCompile(`(?i)[.\s_(\[-](?:cam|ts|scr|screener)[.\s_)\]-]|[.\s_(\[](?:cam|ts|scr|screener)$`)
	telecineTag    = regexp.MustCompile(`(?i)[.\s_(\[]tc[.\s_)\]-]`)
	retailSource   = regexp.MustCompile(`(?i)blu-?ray|web|dvdrip|bdrip|brrip|remux|hdtv`)
)
