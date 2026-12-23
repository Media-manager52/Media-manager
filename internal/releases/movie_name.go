package releases

import (
	"regexp"
	"slices"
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
	dkdub dandub dansub dksubs nortekst norvid dk dan collectors collector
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
	pictureWord = regexp.MustCompile(`^\d{3,4}[pi]$`)
	yearWord    = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	numberWord  = regexp.MustCompile(`^\d{1,2}$`)
	// uploadDate is the rest of a date behind its year: 2023.12.22.
	uploadDate = regexp.MustCompile(`^[ ._\-]\d{2}[ ._\-]\d{2}(?:[^0-9]|$)`)
	// boxSetWord is several films in one upload: trilogy, Quadrologie, duology.
	boxSetWord = regexp.MustCompile(`^(?:di|duo|tri|quadri|quadro|quadra|tetra|penta|hexa|hepta|octa|antho)log(?:y|ie|ia|ies)$`)
	// yearRange is a box set's span right after the title: 1995-2019.
	yearRange = regexp.MustCompile(`((?:19|20)\d{2})[ ._)\]]*(?:-|–|to)[ ._(\[]*((?:19|20)\d{2})(?:$|[^0-9p\-]|-\D)`)
)

// collectionLead are the words before "collection" that make it a box set; a
// Criterion Collection upload is one film.
var collectionLead = wordSet(`complete movie movies film films cut cuts remastered ultimate saga
	the 4k uhd bluray danish dansk nordic`)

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
			// "Lucky.2026.DANiSH.S01E07" is a series of the same name and year.
			return !namesSeason(rest[i+1:])
		case word == "aka":
			return true
		case pictureWord.MatchString(word):
			// Only tags follow the resolution, in any order.
			return slices.Contains(rest[i:], wanted) && !namesSeason(rest[i:])
		case neutralMovieWords[word], ordinalWord.MatchString(word):
		case i == 0 && (word == "1" || word == "i"):
			// "Toy Story I 1995" is the first film.
		case (word == "part" || word == "pt" || word == "chapter") && i+1 < len(rest) && (rest[i+1] == "one" || rest[i+1] == "1" || rest[i+1] == "i"):
			i++
		default:
			// "Druk.Another.Round.2020" carries two of the film's names.
			if again, tail := longestTitlePrefix(strings.Join(rest[i:], " "), titles); again != "" {
				i = len(rest) - len(tail) - 1
				continue
			}
			return strings.Contains(matched, " ") && namesDanish(rest) && !namesSeason(rest)
		}
	}
	return false
}

// namesSeason reports a season or episode among the words of a name.
func namesSeason(words []string) bool {
	for i, word := range words {
		if seasonWord.MatchString(word) || (word == "season" || word == "saeson" || word == "sæson") && i+1 < len(words) && numberWord.MatchString(words[i+1]) {
			return true
		}
	}
	return false
}

func namesDanish(words []string) bool {
	return slices.Contains(words, "danish") || slices.Contains(words, "dansk")
}

// namesBoxSet reads what follows the first film's year: "1995.Trilogy" and
// "1995.2019.Collection" are several films, "1995.Criterion.Collection" is one.
func namesBoxSet(words []string) bool {
	if len(words) > 0 && yearWord.MatchString(words[0]) {
		words = words[1:]
	}
	return len(words) > 0 && (boxSetWord.MatchString(words[0]) || words[0] == "collection" || words[0] == "boxset")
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
			span := yearRange.FindStringSubmatchIndex(releaseTitle)
			if span == nil || releaseTitle[span[2]:span[3]] != word || uploadDate.MatchString(releaseTitle[span[5]:]) {
				return namesBoxSet(rest[i+1:])
			}
			// "(2016-2017)" is one film: its cinema and its disc year.
			first, _ := strconv.Atoi(releaseTitle[span[2]:span[3]])
			last, _ := strconv.Atoi(releaseTitle[span[4]:span[5]])
			return last > first+1
		}
		if boxSetWord.MatchString(word) || word == "boxset" || word == "box" && i+1 < len(rest) && rest[i+1] == "set" ||
			word == "collection" && (i == 0 || collectionLead[rest[i-1]] || numberWord.MatchString(rest[i-1])) {
			return true
		}
	}
	return false
}
