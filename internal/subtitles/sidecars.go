package subtitles

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"uuid"
)

func pairSidecars(videos, inventory []Asset) map[uuid.UUID][]Companion {
	result := map[uuid.UUID][]Companion{}
	for _, asset := range inventory {
		if !subtitleExtensions[strings.ToLower(filepath.Ext(asset.RelativePath))] {
			continue
		}
		matches := make([]Asset, 0, 1)
		for _, video := range videos {
			if strictSidecarMatch(video.RelativePath, asset.RelativePath) && !extraSidecar(video.RelativePath, asset.RelativePath) {
				matches = append(matches, video)
			}
		}
		if len(matches) != 1 {
			continue
		}
		raw, language, forced, hearing := filenameMetadata(matches[0].RelativePath, asset.RelativePath)
		result[matches[0].ID] = append(result[matches[0].ID], Companion{VideoAssetID: matches[0].ID, SubtitleAssetID: asset.ID, RelativePath: asset.RelativePath, Language: language, RawLanguage: raw, Forced: forced, HearingImpaired: hearing})
	}
	return result
}

func strictSidecarMatch(videoPath, sidecarPath string) bool {
	if filepath.Dir(videoPath) != filepath.Dir(sidecarPath) {
		return false
	}
	videoStem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	sidecarStem := strings.TrimSuffix(filepath.Base(sidecarPath), filepath.Ext(sidecarPath))
	return sidecarStem == videoStem || strings.HasPrefix(sidecarStem, videoStem+".")
}

var commentaryTitle = regexp.MustCompile(`(?i)(^|[^\p{L}])(commentary|commentaries|kommentar\p{L}*|audio description|descriptive|visually impaired|synstolk\p{L}*)([^\p{L}]|$)`)

// commentaryTrack reports a track whose title marks it as commentary or audio
// description ("English (Commentary)", "Dansk kommentarspor", "Synstolkning").
func commentaryTrack(title string) bool {
	return commentaryTitle.MatchString(title)
}

// extraSidecar reports a subtitle that names itself as belonging to a sample
// or trailer of the video ("Movie.sample.da.srt"). It shares the feature's
// name prefix but not its dialogue, so it is neither evidence for the
// feature's language nor a companion to publish.
func extraSidecar(videoPath, sidecarPath string) bool {
	videoStem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	sidecarStem := strings.TrimSuffix(filepath.Base(sidecarPath), filepath.Ext(sidecarPath))
	for _, token := range strings.Split(strings.TrimPrefix(sidecarStem, videoStem), ".") {
		switch strings.ToLower(strings.TrimSpace(token)) {
		case "sample", "samples", "trailer", "trailers", "extra", "extras", "bonus", "featurette", "commentary", "kommentar", "kommentarspor":
			return true
		}
	}
	return false
}

func filenameMetadata(videoPath, sidecarPath string) (string, string, *bool, *bool) {
	videoStem := strings.TrimSuffix(filepath.Base(videoPath), filepath.Ext(videoPath))
	sidecarStem := strings.TrimSuffix(filepath.Base(sidecarPath), filepath.Ext(sidecarPath))
	suffix := strings.TrimPrefix(sidecarStem, videoStem)
	suffix = strings.TrimPrefix(suffix, ".")
	var raw, canonical string
	var forced, hearing *bool
	conflictingLanguage := false
	for _, token := range strings.Split(suffix, ".") {
		// SDH is also a valid ISO language code. In subtitle filenames these
		// explicit qualifiers must not become a second, conflicting language.
		switch strings.ToLower(strings.TrimSpace(token)) {
		case "forced":
			forced = boolPointer(true)
			continue
		case "sdh", "hearing-impaired", "hearingimpaired":
			hearing = boolPointer(true)
			continue
		case "hi":
			if canonical != "" {
				hearing = boolPointer(true)
				continue
			}
		}
		if value, ok := CanonicalLanguage(token); ok {
			if canonical != "" && canonical != value {
				raw, canonical = "", ""
				conflictingLanguage = true
				continue
			}
			if !conflictingLanguage {
				raw, canonical = token, value
			}
			continue
		}
	}
	return raw, canonical, forced, hearing
}

func explicitTrue(value *bool, tagged bool) *bool {
	if value != nil && *value || tagged {
		return boolPointer(true)
	}
	return nil
}

func hasExactTag(value, wanted string) bool {
	for _, token := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return r < 'a' || r > 'z' }) {
		if token == wanted {
			return true
		}
	}
	return false
}

func hasHearingImpairedTag(value string) bool {
	value = strings.ToLower(value)
	return strings.Contains(value, "hearing impaired") || strings.Contains(value, "hearing-impaired")
}

func boolPointer(value bool) *bool { return &value }

func sortedKeys(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
