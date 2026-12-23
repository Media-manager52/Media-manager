package stremio

import (
	"regexp"
	"strings"
)

func qualityFromFacts(r usenetRelease) string {
	// A stated resolution (measured from the file, or the indexer's) wins
	// over the name: a "2160p" upload measured at 1080p is 1080p.
	if resolution := strings.ToLower(r.value("resolution")); resolution != "" {
		if quality := qualityFromText(resolution); quality != "" {
			return quality
		}
	}
	return qualityFromText(strings.ToLower(r.Title))
}

func qualityFromText(text string) string {
	switch {
	case strings.Contains(text, "2160p"), strings.Contains(text, "3840x"):
		return "2160p"
	case strings.Contains(text, "1440p"), strings.Contains(text, "2560x1440"):
		return "1440p"
	case strings.Contains(text, "1080p"), strings.Contains(text, "1920x"):
		return "1080p"
	case strings.Contains(text, "1080i"):
		// Danish TV recordings; ranked beside 720p (resolutionRank).
		return "1080i"
	case strings.Contains(text, "720p"), strings.Contains(text, "1280x"):
		return "720p"
	case strings.Contains(text, "576p"):
		return "576p"
	case strings.Contains(text, "480p"):
		return "480p"
	case strings.Contains(text, "4k"), strings.Contains(text, "uhd"):
		return "2160p"
	}
	return ""
}
func mergeQualityFacts(base usenetRelease, group []streamEntry) usenetRelease {
	qualityFields := map[string]bool{"resolution": true, "source": true, "video_codec": true, "audio_codec": true, "audio_channels": true, "dynamic_range": true, "frame_rate": true, "duration": true}
	have := map[string]bool{}
	for _, fact := range base.Facts {
		if fact.State == "observed" || fact.State == "inferred" {
			have[fact.Name] = true
		}
	}
	for _, entry := range group {
		if entry.release.ID == base.ID {
			continue
		}
		for _, fact := range entry.release.Facts {
			if !qualityFields[fact.Name] || have[fact.Name] || fact.State != "observed" && fact.State != "inferred" {
				continue
			}
			base.Facts = append(base.Facts, fact)
			have[fact.Name] = true
		}
	}
	return base
}
func metadataScore(r usenetRelease) int {
	score := 0
	if qualityFromFacts(r) != "" {
		score += 4
	}
	if r.value("video_codec") != "" {
		score += 2
	}
	if r.value("audio_codec") != "" {
		score++
	}
	return score
}

func hasDolbyVision(r usenetRelease) bool {
	if strings.Contains(strings.ToLower(r.value("dynamic_range")), "dolby_vision") {
		return true
	}
	return dolbyVisionTag.MatchString(r.Title)
}

var hdr10PlusTag = regexp.MustCompile(`hdr10(?:plus|p(?:[.\s_-]|$))`)

func hasHDR10Plus(r usenetRelease) bool {
	dynamic := strings.ToLower(r.value("dynamic_range"))
	title := strings.ToLower(r.Title)
	return strings.Contains(dynamic, "hdr10plus") || strings.Contains(title, "hdr10+") || hdr10PlusTag.MatchString(title)
}

func hasHDR(r usenetRelease) bool {
	return strings.Contains(strings.ToLower(r.value("dynamic_range")), "hdr") || hdrTag.MatchString(r.Title)
}

func hasHLG(r usenetRelease) bool {
	dynamic := strings.ToLower(r.value("dynamic_range"))
	return strings.Contains(dynamic, "hlg") || hlgTag.MatchString(r.Title)
}
