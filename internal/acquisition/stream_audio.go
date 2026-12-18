package acquisition

import (
	"strconv"
)

// spokenLanguages are the languages of the programme's own audio tracks,
// the default track first, and of its extra tracks (commentary, audio
// description). keepIndexer reports whether the indexer's own language
// attribute may still stand in: only when a track is unnamed and the
// upload's NFO names nothing either.
func spokenLanguages(media MeasuredMedia) (spoken, extra []string, keepIndexer bool) {
	unknownSpoken := false
	for _, track := range orderedAudio(media.Audio) {
		switch {
		case track.Extra:
			extra = appendUnique(extra, track.Language)
		case track.Language == "":
			unknownSpoken = true
		default:
			spoken = appendUnique(spoken, track.Language)
		}
	}
	switch {
	case unknownSpoken:
		// An untagged track: the NFO that came with the upload names the
		// audio languages.
		for _, language := range media.NFOAudio {
			spoken = appendUnique(spoken, language)
		}
		return spoken, extra, len(media.NFOAudio) == 0
	case len(spoken) == 1 && spoken[0] == "en" && len(media.NFOAudio) > 0 && !containsString(media.NFOAudio, "en"):
		// Matroska calls a track without a language element English, so a
		// lone "English" track is doubtful when the upload's own NFO names
		// only other audio languages. Neither source is then trusted.
		return nil, extra, false
	}
	return spoken, extra, false
}

// orderedAudio lists the default track first, as players pick it.
func orderedAudio(tracks []MeasuredAudio) []MeasuredAudio {
	out := make([]MeasuredAudio, 0, len(tracks))
	for _, track := range tracks {
		if track.Default {
			out = append(out, track)
		}
	}
	for _, track := range tracks {
		if !track.Default {
			out = append(out, track)
		}
	}
	return out
}

func mainAudio(tracks []MeasuredAudio) *MeasuredAudio {
	ordered := orderedAudio(tracks)
	for index := range ordered {
		if !ordered[index].Extra {
			return &ordered[index]
		}
	}
	return nil
}

func containsString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// measuredResolution names the picture by its width as well as its height:
// a 3840x1600 widescreen film is 2160p, not 1440p.
func measuredResolution(width, height int) string {
	switch {
	case width >= 3200 || height >= 2000:
		return "2160p"
	case width >= 2200 || height >= 1300:
		return "1440p"
	case width >= 1700 || height >= 1000:
		return "1080p"
	case width >= 1100 || height >= 700:
		return "720p"
	case width >= 700 || height >= 540:
		return "576p"
	case width > 0:
		return "480p"
	}
	return ""
}

// channelLabel uses the indexers' own wording ("6 channels"), which stream
// cards turn into "5.1". Only the layouts cards name are given.
func channelLabel(channels int) string {
	switch channels {
	case 1, 2, 6, 8:
		return strconv.Itoa(channels) + " channels"
	}
	return ""
}
