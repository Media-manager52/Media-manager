package streamingstore

import (
	"regexp"
	"strings"
)

// nameHints is the order a title is classified in: the first matching pattern
// wins. The patterns follow premeasure's name hints: NORDIC, DANISH and MULTI
// as words, then DK between separators.
var nameHints = []struct {
	label   string
	pattern *regexp.Regexp
}{
	{"NORDiC", regexp.MustCompile(`(?i)\bnordic\b`)},
	{"DANiSH", regexp.MustCompile(`(?i)\bdanish\b`)},
	{"MULTi", regexp.MustCompile(`(?i)\bmulti\b`)},
	{"DK", regexp.MustCompile(`(?i)[.\- ]dk[.\- ]`)},
}

// nameHint classifies one release title into exactly one hint.
func nameHint(title string) string {
	for _, hint := range nameHints {
		if hint.pattern.MatchString(title) {
			return hint.label
		}
	}
	return noNameHint
}

// formatSuffixes are trailing release-format words after a "-" that are not
// release groups (for example WEB-DL and Blu-Ray).
var formatSuffixes = map[string]bool{
	"dl": true, "ray": true, "rip": true, "web": true, "webdl": true, "webrip": true,
	"bluray": true, "bdrip": true, "brrip": true, "hdrip": true, "hdtv": true,
	"remux": true, "x264": true, "x265": true, "h264": true, "h265": true,
	"hevc": true, "av1": true, "aac": true, "ac3": true, "dts": true,
	"proper": true, "repack": true, "internal": true,
}

// releaseGroupName is the text after the last "-" of a release title,
// lowercased and alphanumeric only; "" when there is no group or the suffix
// is a release format such as WEB-DL.
func releaseGroupName(title string) string {
	index := strings.LastIndex(title, "-")
	if index < 0 {
		return ""
	}
	group := normalizeReleaseGroup(title[index+1:])
	if group == "" || isFormatSuffix(group) {
		return ""
	}
	return group
}

// isFormatSuffix catches both single format words and compound tails such as
// DDP5.1/H264 that survive normalization when a title has no release group.
func isFormatSuffix(group string) bool {
	if formatSuffixes[group] {
		return true
	}
	for _, prefix := range []string{"dl", "ray", "rip", "web", "bluray", "bdrip", "brrip", "hdrip", "hdtv", "remux", "x264", "x265", "h264", "h265", "hevc", "av1", "aac", "ac3", "eac3", "dts", "ddp", "dd", "truehd", "atmos", "flac", "opus", "10bit", "hdr"} {
		if strings.HasPrefix(group, prefix) {
			return true
		}
	}
	return false
}
