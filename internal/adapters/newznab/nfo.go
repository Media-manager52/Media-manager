package newznab

import (
	"regexp"
)

// NFOLanguages is the subtitle and audio language evidence in a release NFO.
//
// A list is "known" only when the NFO states it completely and every entry is
// a recognized language: a MediaInfo report whose every Text (or Audio)
// section names a recognized language, or a release-group line such as
// "SUBTITLES....: DANISH, FINNISH" or "Subtitles: None". Anything partial,
// unrecognized or narrative leaves the list unknown, so a caller can tell
// "the NFO says there is no Danish" from "the NFO does not say".
type NFOLanguages struct {
	Subtitles      []string
	SubtitlesKnown bool
	Audio          []string
	AudioKnown     bool
	// AudioMentions are languages a release-group "Audio" line names. They are
	// only positive evidence: such lines often mix codecs and languages.
	AudioMentions []string
}

// nfoLanguageNames is deliberately strict. The general language parser accepts
// any two- or three-letter tag, which would read "Subtitles: No" as Norwegian;
// an NFO decision may only rely on names and codes listed here.
var nfoLanguageNames = map[string]string{
	"da": "da", "dan": "da", "danish": "da", "dansk": "da", "danske": "da", "dk": "da",
	"en": "en", "eng": "en", "english": "en", "engelsk": "en",
	"sv": "sv", "swe": "sv", "swedish": "sv", "svensk": "sv", "se": "sv",
	"nb": "no", "nob": "no", "nn": "no", "nno": "no", "nor": "no", "norwegian": "no", "norsk": "no", "bokmal": "no", "bokmål": "no", "nynorsk": "no",
	"fi": "fi", "fin": "fi", "finnish": "fi", "finsk": "fi", "suomi": "fi",
	"is": "is", "isl": "is", "ice": "is", "icelandic": "is",
	"de": "de", "deu": "de", "ger": "de", "german": "de", "deutsch": "de", "tysk": "de",
	"fr": "fr", "fra": "fr", "fre": "fr", "french": "fr", "fransk": "fr",
	"es": "es", "spa": "es", "spanish": "es", "castilian": "es", "spansk": "es",
	"it": "it", "ita": "it", "italian": "it",
	"pt": "pt", "por": "pt", "portuguese": "pt",
	"nl": "nl", "nld": "nl", "dut": "nl", "dutch": "nl", "flemish": "nl",
	"pl": "pl", "pol": "pl", "polish": "pl",
	"cs": "cs", "ces": "cs", "cze": "cs", "czech": "cs",
	"sk": "sk", "slk": "sk", "slo": "sk", "slovak": "sk",
	"sl": "sl", "slv": "sl", "slovenian": "sl", "slovene": "sl",
	"hr": "hr", "hrv": "hr", "croatian": "hr",
	"sr": "sr", "srp": "sr", "serbian": "sr",
	"bg": "bg", "bul": "bg", "bulgarian": "bg",
	"ro": "ro", "ron": "ro", "rum": "ro", "romanian": "ro",
	"hu": "hu", "hun": "hu", "hungarian": "hu",
	"el": "el", "ell": "el", "gre": "el", "greek": "el",
	"tr": "tr", "tur": "tr", "turkish": "tr",
	"ru": "ru", "rus": "ru", "russian": "ru",
	"uk": "uk", "ukr": "uk", "ukrainian": "uk",
	"et": "et", "est": "et", "estonian": "et",
	"lv": "lv", "lav": "lv", "latvian": "lv",
	"lt": "lt", "lit": "lt", "lithuanian": "lt",
	"ar": "ar", "ara": "ar", "arabic": "ar",
	"he": "he", "heb": "he", "hebrew": "he",
	"fa": "fa", "fas": "fa", "per": "fa", "persian": "fa",
	"hi": "hi", "hin": "hi", "hindi": "hi",
	"th": "th", "tha": "th", "thai": "th",
	"vi": "vi", "vie": "vi", "vietnamese": "vi",
	"id": "id", "ind": "id", "indonesian": "id",
	"ms": "ms", "msa": "ms", "may": "ms", "malay": "ms",
	"fil": "fil", "filipino": "fil", "tagalog": "fil",
	"ja": "ja", "jpn": "ja", "japanese": "ja",
	"ko": "ko", "kor": "ko", "korean": "ko",
	"zh": "zh", "zho": "zh", "chi": "zh", "chinese": "zh", "mandarin": "zh", "cantonese": "zh",
	"ca": "ca", "cat": "ca", "catalan": "ca",
	"eu": "eu", "eus": "eu", "baq": "eu", "basque": "eu",
	"gl": "gl", "glg": "gl", "galician": "gl",
	// Names only: their short codes collide with ordinary words.
	"azerbaijani": "az", "georgian": "ka", "armenian": "hy", "albanian": "sq", "macedonian": "mk",
	"bosnian": "bs", "belarusian": "be", "kazakh": "kk", "uzbek": "uz", "mongolian": "mn",
	"bengali": "bn", "bangla": "bn", "tamil": "ta", "telugu": "te", "urdu": "ur", "punjabi": "pa",
	"marathi": "mr", "kannada": "kn", "malayalam": "ml", "gujarati": "gu", "swahili": "sw",
	"afrikaans": "af", "welsh": "cy", "irish": "ga", "khmer": "km", "lao": "lo", "burmese": "my",
	"nepali": "ne", "sinhala": "si", "tajik": "tg", "kurdish": "ku", "pashto": "ps", "amharic": "am",
}

// nfoQualifiers describe a subtitle entry without naming a language.
var nfoQualifiers = map[string]bool{
	"forced": true, "sdh": true, "cc": true, "full": true, "retail": true, "srt": true, "pgs": true,
	"vobsub": true, "ass": true, "ssa": true, "sup": true, "utf": true, "embedded": true, "external": true,
	"internal": true, "subs": true, "sub": true, "subtitles": true, "subtitle": true, "and": true, "og": true,
	"simplified": true, "traditional": true, "hearing": true, "impaired": true, "commentary": true,
	"brazilian": true, "brazil": true, "latin": true, "american": true, "european": true, "canadian": true,
	"text": true, "image": true, "bitmap": true, "idx": true,
}

// nfoNone is an explicit statement that a release has no subtitles. A bare
// "No" is not accepted: it is also Norwegian's language code.
var nfoNone = map[string]bool{"none": true, "n/a": true, "na": true, "-": true, "ingen": true, "nope": true}

var (
	nfoBreak         = regexp.MustCompile(`(?i)<br\s*/?>`)
	nfoTag           = regexp.MustCompile(`<[^>]{0,200}>`)
	nfoBBCode        = regexp.MustCompile(`(?i)\[/?[a-z*]{1,10}(?:=[^\]]{0,100})?\]`)
	nfoHeading       = regexp.MustCompile(`(?i)^(general|video|audio|text|menu|chapters?)(?:\s*#\s*\d+)?$`)
	nfoSceneSubtitle = regexp.MustCompile(`(?i)(?:^|[^a-z])(subtitles?|subtitle\(s\)|subs|subtitle languages|undertekster|tekster)[\s._]*[:=]\s*(.*)$`)
	nfoSceneAudio    = regexp.MustCompile(`(?i)(?:^|[^a-z])(audio|languages?|sprog|lyd)[\s._]*[:=]\s*(.*)$`)
	nfoColumnBreak   = regexp.MustCompile(`\s{3,}`)
	nfoLanguageWord  = regexp.MustCompile(`\p{L}+`)
	nfoEnumerated    = regexp.MustCompile(`^\s*\d{1,2}\s*[:.)]\s*`)
	nfoParenthetical = regexp.MustCompile(`\([^)]{0,40}\)`)
)
