package releases

import (
	"regexp"
	"strconv"
	"strings"
)

// A film upload without a matching ID is recognised by its name and year. The
// name must then be the film's own: "Logan.Lucky.2017" begins with "Logan" and
// carries the right year, but it is another film. Only the words below may
// stand between the saved title and the year.
var neutralMovieWords = wordSet(`
	aka the movie film a edition version cut
	extended uncut unrated uncensored director directors dc theatrical roadshow final ultimate special limited
	remastered remaster restored remuxed anniversary criterion collection colorized imax open matte
	internal repack proper real rerip complete retail hybrid custom
	3d 4k uhd hdr hdr10 dv 2160p 1080p 1080i 720p 576p 480p
	bluray blu ray bdrip brrip bdremux remux web dl webdl webrip dvdrip dvd hdtv x264 x265 h264 h265 h 264 265 hevc avc xvid
	multi dual ml dubbed dub subbed subs sub audio nl en eng english danish dansk nordic nordisk
	swedish norwegian finnish icelandic german french truefrench vostfr italian ita spanish castellano latino portuguese
	dutch nederlands flemish polish czech hungarian russian japanese korean hindi chinese`)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

var (
	ordinalWord = regexp.MustCompile(`^\d{1,3}(?:st|nd|rd|th)$`)
	seasonWord  = regexp.MustCompile(`^s\d{1,3}(?:e\d{1,4})*$`)
	// boxSetWord is several films in one upload: trilogy, Quadrologie, duology.
	boxSetWord = regexp.MustCompile(`^(?:di|duo|tri|quadri|quadro|quadra|tetra|penta|hexa|hepta|octa|antho)log(?:y|ie|ia|ies)$`)
	// yearRange is a box set's span right after the title: 1995-2019.
	yearRange = regexp.MustCompile(`((?:19|20)\d{2})[ ._)\]]*(?:-|–|to)[ ._(\[]*((?:19|20)\d{2})(?:$|[^0-9p\-]|-\D)`)
)

// collectionLead are the words before "collection" that make it a box set; a
// Criterion Collection upload is one film.
var collectionLead = wordSet(`complete movie movies film films cut cuts remastered ultimate saga`)

// longestTitlePrefix is the longest spelling of titles that a normalized
// release name begins with, and the words after it.
func longestTitlePrefix(release string, titles []string) (string, []string) {
	matched := ""
	for _, title := range titles {
		for _, spelling := range TitleSpellings(title) {
			prefix := normalizedTitleWords(spelling)
			if prefix != "" && len(prefix) > len(matched) && (release == prefix || strings.HasPrefix(release, prefix+" ")) {
				matched = prefix
			}
		}
	}
	return matched, strings.Fields(strings.TrimPrefix(release, matched))
}

// MovieNameCarriesYear reports whether a release name is one of titles followed
// by year, with nothing between them that makes it another film. An upload
// with a Danish language tag may also carry the film's Danish subtitle, when
// the title before it is more than one word.
func MovieNameCarriesYear(releaseTitle string, year uint16, titles []string) bool {
	if !TitleContainsYear(releaseTitle, year) {
		return false
	}
	matched, rest := longestTitlePrefix(normalizedTitleWords(releaseTitle), titles)
	wanted := strconv.Itoa(int(year))
	if matched == "" || strings.Contains(" "+matched+" ", " "+wanted+" ") {
		// An event year moved within the title, or a title with its own year.
		return true
	}
	for i := 0; i < len(rest); i++ {
		word := rest[i]
		switch {
		case word == wanted:
			// "Lucky.2026.S01E07" is a series of the same name and year.
			return i+1 >= len(rest) || !seasonWord.MatchString(rest[i+1])
		case word == "aka":
			return true
		case neutralMovieWords[word], ordinalWord.MatchString(word):
		case i == 0 && (word == "1" || word == "i"):
			// "Toy Story I 1995" is the first film.
		case (word == "part" || word == "chapter") && i+1 < len(rest) && (rest[i+1] == "one" || rest[i+1] == "1" || rest[i+1] == "i"):
			i++
		default:
			return strings.Contains(matched, " ") && danishLanguageToken.MatchString(releaseTitle) && !seasonBeforeYear(rest, wanted)
		}
	}
	return false
}

func seasonBeforeYear(words []string, year string) bool {
	for _, word := range words {
		if word == year {
			return false
		}
		if seasonWord.MatchString(word) {
			return true
		}
	}
	return false
}

// MovieBoxSet reports an upload that holds several films (Toy Story Trilogy,
// Toy.Story.Collection.1995-2019). The player cannot tell which file is the
// requested film.
func MovieBoxSet(releaseTitle string, titles []string) bool {
	release := normalizedTitleWords(releaseTitle)
	matched, rest := longestTitlePrefix(release, titles)
	if matched == "" {
		return false
	}
	for i, word := range rest {
		if len(word) == 4 && (strings.HasPrefix(word, "19") || strings.HasPrefix(word, "20")) {
			if _, err := strconv.Atoi(word); err != nil {
				continue
			}
			span := yearRange.FindStringSubmatch(releaseTitle)
			if span == nil || span[1] != word {
				return false
			}
			// "(2016-2017)" is one film: its cinema and its disc year.
			first, _ := strconv.Atoi(span[1])
			last, _ := strconv.Atoi(span[2])
			return last > first+1
		}
		if boxSetWord.MatchString(word) || word == "boxset" || word == "box" && i+1 < len(rest) && rest[i+1] == "set" ||
			word == "collection" && (i == 0 || collectionLead[rest[i-1]]) {
			return true
		}
	}
	return false
}
