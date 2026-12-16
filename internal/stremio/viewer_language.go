package stremio

import (
	"context"
	"strings"
)

// Language is the person's own language preference for stream lists:
//
//   - "danish_audio":     Danish speech first.
//   - "danish_subtitles": Danish subtitles first.
//   - "":                 no requirement (the profile's normal ordering).
const (
	LanguageAny             = ""
	LanguageDanishAudio     = "danish_audio"
	LanguageDanishSubtitles = "danish_subtitles"
)

// ValidLanguage accepts the stored language preference values.
func ValidLanguage(language string) bool {
	switch language {
	case LanguageAny, LanguageDanishAudio, LanguageDanishSubtitles:
		return true
	}
	return false
}

func languageCacheSuffix(ctx context.Context) string {
	if language := viewerFrom(ctx).Language; language != "" && ValidLanguage(language) {
		return "|lang:" + language
	}
	return ""
}

// subtitlePreferenceRank favours cards with Danish subtitle evidence.
func subtitlePreferenceRank(card map[string]any) int {
	name, _ := card["name"].(string)
	title, _ := card["title"].(string)
	text := name + " " + title
	switch {
	case strings.Contains(text, "Danske undertekster"):
		return 2
	case strings.Contains(text, "Sandsynligvis danske undertekster"), strings.Contains(text, "Måske danske undertekster"):
		return 1
	}
	return 0
}

// languagePreferenceRank is the person's explicit language preference for a
// stream card, higher first.
func languagePreferenceRank(card map[string]any, language string) int {
	switch language {
	case LanguageDanishAudio:
		return speechRank(card)
	case LanguageDanishSubtitles:
		return subtitlePreferenceRank(card)
	}
	return 0
}

// languageHint explains in plain Danish what the saved choice does.
func languageHint(language string) string {
	switch language {
	case LanguageDanishAudio:
		return "Vi vælger versioner med dansk tale først."
	case LanguageDanishSubtitles:
		return "Vi vælger versioner med danske undertekster først."
	default:
		return "Sproget er ikke et krav; vi vælger den bedste version."
	}
}
