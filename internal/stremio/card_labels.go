package stremio

import (
	"fmt"
	"math"
	"strings"
)

// friendlySize formats a file size in plain Danish style ("850 MB", "4,2 GB"
// below 10 GB, or "14 GB"). Tiny or unknown sizes are left out.
func friendlySize(bytes int64) string {
	const (
		mb = 1 << 20
		gb = 1 << 30
	)
	if bytes < mb {
		return ""
	}
	if bytes < gb {
		roundedMB := math.Round(float64(bytes) / float64(mb))
		if roundedMB >= 1024 {
			return "1,0 GB"
		}
		return fmt.Sprintf("%.0f MB", roundedMB)
	}
	val := float64(bytes) / float64(gb)
	if math.Round(val*10) < 100 {
		return strings.Replace(fmt.Sprintf("%.1f GB", val), ".", ",", 1)
	}
	return fmt.Sprintf("%.0f GB", math.Round(val))
}

// friendlyRange spells the picture format out; Dolby Vision releases nearly
// always carry an HDR10 base layer, so only the best one is named.
func friendlyRange(r usenetRelease) string {
	if label := dynamicRangeLabel(r); label == "DV" {
		return "Dolby Vision"
	} else {
		return label
	}
}

// speechLabel is "Engelsk tale", "Engelsk og tysk tale", "Tysk tale +
// originalsprog" or "Engelsk tale (+2 sprog)". Danish speech always comes first.
func speechLabel(r usenetRelease) string {
	if hasDanishAudio(r) {
		return "Dansk tale"
	}
	values := r.values("audio_languages")
	if len(values) == 0 {
		values = r.values("language")
	}
	if len(values) == 0 && mayHaveDanishSpeech(r) {
		return maybeDanishSpeech
	}
	titleValues, multi, dual, original := titleAudioCodes(r.Title)
	if isMeasured(r) {
		// The file was read: the name's language tags no longer count.
		titleValues, multi, dual, original = nil, false, false, false
	}
	if len(values) == 0 {
		values = titleValues
	}
	names := []string{}
	if list := languageNames(values); list != "" {
		for _, name := range strings.Split(list, ", ") {
			if da := danishLanguageNames[name]; da != "" && name != "None" {
				names = append(names, da)
			}
		}
	}
	switch {
	case len(names) == 0 && multi:
		return "Flere sprog"
	case len(names) == 0 && dual:
		return "To sprog"
	case len(names) == 0:
		return ""
	case len(names) == 1 && multi:
		return capitalize(names[0]) + " tale (+ flere sprog)"
	case len(names) == 1 && original:
		return capitalize(names[0]) + " tale + originalsprog"
	case len(names) == 1:
		return capitalize(names[0]) + " tale"
	case len(names) == 2:
		return capitalize(names[0]) + " og " + names[1] + " tale"
	}
	return fmt.Sprintf("%s tale (+%d sprog)", capitalize(names[0]), len(names)-1)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	return strings.ToUpper(string(runes[0])) + string(runes[1:])
}

// titleAudioCodes reads audio languages from scene tags after the title.
//
// "GERMAN.DL" (German scene "Dual Language") is the named language plus the
// original language, and "GERMAN.ML" is several; "WEB-DL" is not, because
// "DL" only counts right after a language word.
func titleAudioCodes(title string) (codes []string, multi, dual, original bool) {
	rest := title
	if loc := releaseTagStart.FindStringIndex(title); loc != nil {
		rest = title[loc[0]:]
	}
	previousWasLanguage := false
	for _, token := range releaseTokenSep.Split(strings.ToLower(rest), -1) {
		switch token {
		case "multi":
			multi = true
		case "dual":
			dual = true
		case "dl":
			original = original || previousWasLanguage
		case "ml":
			multi = multi || previousWasLanguage
		}
		code := titleLanguages[token]
		if code != "" {
			codes = append(codes, code)
		}
		previousWasLanguage = code != ""
	}
	return codes, multi, dual, original
}

// friendlySubtitles only speaks about Danish subtitles, and only when there
// is something to say. Unknown is the normal case and is left out.
func friendlySubtitles(r usenetRelease) string {
	label := r.subtitleLabel()
	switch {
	case strings.Contains(label, "Conflicting"):
		return "Måske danske undertekster"
	case strings.Contains(label, "Release tag"):
		return "Sandsynligvis danske undertekster"
	case strings.HasPrefix(label, "🇩🇰"):
		return "Danske undertekster"
	}
	return ""
}

// friendlySound is "Dolby Atmos 7.1", "DTS-HD 5.1" or "AAC stereo".
// Only the first (main) track is described.
func friendlySound(r usenetRelease) string {
	codec := firstPart(releaseDetail("audio_codec", r.value("audio_codec")))
	if codec == "" {
		codec = titleAudioLabel(r.Title)
	}
	if atmosTag.MatchString(r.Title) && !strings.Contains(codec, "Atmos") {
		codec = joinNonEmpty(" ", codec, "Atmos")
	}
	channels := firstPart(releaseDetail("audio_channels", r.value("audio_channels")))
	if channels == "" {
		channels = titleChannelsLabel(r.Title)
	}
	if strings.Contains(codec, "Atmos") {
		// "DTS-HD MA Atmos" is a name listing two tracks; Atmos is the one
		// the viewer cares about.
		codec = "Atmos"
	}
	codec = soundNames.Replace(codec)
	switch {
	case channels == "2.0" && codec == "":
		return "Stereo"
	case channels == "2.0":
		return codec + " stereo"
	case codec == "" && channels != "":
		return channels + " lyd"
	}
	return joinNonEmpty(" ", codec, channels)
}

func firstPart(value string) string {
	first, _, _ := strings.Cut(value, " / ")
	return strings.TrimSpace(first)
}

var soundNames = strings.NewReplacer(
	"TrueHD Atmos", "Dolby Atmos", "EAC3 Atmos", "Dolby Atmos", "TrueHD", "Dolby TrueHD",
	"DTS-HD MA", "DTS-HD", "EAC3", "Dolby Digital+", "AC3", "Dolby Digital", "Atmos", "Dolby Atmos",
)

// friendlySource says where the picture comes from.
func friendlySource(r usenetRelease) string {
	switch max(sourceRankFromValue(r.value("source")), titleSourceRank(r.Title)) {
	case 6:
		return "Blu-ray i fuld kvalitet"
	case 5:
		return "Blu-ray"
	case 4:
		return "Streamingtjeneste"
	case 3:
		return "Optaget fra streaming"
	case 2:
		return "Optaget fra tv"
	}
	if camTag.MatchString(r.Title) {
		return "Filmet i biografen"
	}
	return ""
}

func friendlyPack(r usenetRelease) string {
	switch {
	case multiSeasonTag.MatchString(r.Title), seasonListTag.MatchString(r.Title):
		return "Flere sæsoner i én pakke"
	case coversSeveralSeasons(r.Title):
		return "Hele serien i én pakke"
	case r.value("release_scope") == "season_pack" || isSeasonPack(r.Title):
		return "Hele sæsonen i én pakke"
	}
	return ""
}
