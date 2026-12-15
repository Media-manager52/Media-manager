package stremio

import (
	"regexp"
	"strings"
	"unicode"
)

// Pure release-name key helpers used by release grouping and release bans.

var titleNoise = regexp.MustCompile(`[^a-z0-9]+`)

func normalizeReleaseTitle(value string) string {
	return titleNoise.ReplaceAllString(strings.ToLower(value), "")
}

// Release-ban keys ignore punctuation and indexer/language noise while keeping
// resolution and episode tokens distinct. They never return an empty key for
// degenerate names, so a ban can never turn into a wildcard.
var (
	banIgnoredTokens = regexp.MustCompile(`(?i)(^|[^a-z0-9])(?:sample|nortekst|norvid|dansub|dksubs|dkdub|danish|nordic|dansk|multi|dk)([^a-z0-9]|$)`)
	banBracketNoise  = regexp.MustCompile(`\[[^\[\]]*\]|\([^()]*\)|\{[^{}]*\}`)
	banGroupSuffix   = regexp.MustCompile(`-([\pL\pN]{1,24})$`)
)

var banMeaningfulBracketTokens = map[string]bool{
	"web": true, "webdl": true, "webrip": true, "bluray": true, "brrip": true,
	"bdrip": true, "hdtv": true, "dvdrip": true, "remux": true, "hdrip": true,
	"pdtv": true, "dvd": true, "x264": true, "x265": true, "h264": true,
	"h265": true, "hevc": true, "avc": true, "av1": true, "hdr": true,
	"hdr10": true, "dv": true, "dovi": true, "atmos": true, "truehd": true,
	"dts": true, "ac3": true, "aac": true, "flac": true,
}

var banGroupStopTokens = map[string]bool{
	"dl": true, "hd": true, "web": true, "webdl": true, "webrip": true,
	"bluray": true, "brrip": true, "bdrip": true, "hdtv": true, "dvdrip": true,
	"remux": true, "hdrip": true, "pdtv": true, "dvd": true, "cam": true,
	"camrip": true, "hdcam": true, "hdts": true, "x264": true, "x265": true,
	"h264": true, "h265": true, "hevc": true, "avc": true, "av1": true,
	"xvid": true, "divx": true, "aac": true, "ac3": true, "eac3": true,
	"ddp": true, "dts": true, "dtshd": true, "truehd": true, "atmos": true,
	"flac": true, "mp3": true, "opus": true, "lpcm": true, "pcm": true,
	"hdr": true, "hdr10": true, "hdr10plus": true, "dv": true, "dovi": true,
	"sdr": true, "proper": true, "repack": true, "internal": true,
}

var banCommonTokens = map[string]bool{
	"movie": true, "film": true, "show": true, "series": true, "video": true,
	"audio": true, "unknown": true, "the": true, "a": true, "an": true,
	"and": true, "of": true, "in": true, "to": true, "on": true, "for": true,
	"grp": true, "group": true, "release": true, "sample": true,
	"480p": true, "540p": true, "576p": true, "720p": true, "1080p": true,
	"1080i": true, "2160p": true, "4k": true, "uhd": true,
	"web": true, "dl": true, "webdl": true, "webrip": true, "bluray": true,
	"brrip": true, "bdrip": true, "hdtv": true, "dvdrip": true, "remux": true,
	"hdrip": true, "pdtv": true, "dvd": true, "cam": true, "camrip": true,
	"hdcam": true, "hdts": true, "x264": true, "x265": true, "h264": true,
	"h265": true, "hevc": true, "avc": true, "av1": true, "xvid": true,
	"divx": true, "aac": true, "ac3": true, "eac3": true, "ddp": true,
	"dts": true, "truehd": true, "atmos": true, "flac": true, "mp3": true,
	"opus": true, "lpcm": true, "pcm": true, "hdr": true, "hdr10": true,
	"hdr10plus": true, "dv": true, "dovi": true, "sdr": true, "10bit": true,
	"8bit": true, "mkv": true, "mp4": true, "avi": true, "m4v": true,
}

func releaseTokens(value string) []string {
	var tokens []string
	var token strings.Builder
	flush := func() {
		if token.Len() > 0 {
			tokens = append(tokens, token.String())
			token.Reset()
		}
	}
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			token.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func stripBanBrackets(value string) string {
	return banBracketNoise.ReplaceAllStringFunc(value, func(match string) string {
		content := match[1 : len(match)-1]
		for _, token := range releaseTokens(content) {
			if strings.IndexFunc(token, unicode.IsDigit) >= 0 || banMeaningfulBracketTokens[token] {
				return " " + content + " "
			}
		}
		return " "
	})
}

func stripBanIgnoredTokens(value string) string {
	for {
		next := banIgnoredTokens.ReplaceAllString(value, "$1")
		if next == value {
			return next
		}
		value = next
	}
}

func releaseHasMetadataToken(value string) bool {
	for _, token := range releaseTokens(value) {
		if strings.IndexFunc(token, unicode.IsDigit) >= 0 || banMeaningfulBracketTokens[token] {
			return true
		}
	}
	return false
}

// cleanBanRelease removes bracket noise and ignored hints/sample tags, then
// splits a scene-style trailing release group suffix from the rest.
func cleanBanRelease(value string) (body, group string) {
	cleaned := stripBanIgnoredTokens(stripBanBrackets(value))
	cleaned = strings.TrimRightFunc(strings.TrimSpace(cleaned), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	match := banGroupSuffix.FindStringSubmatchIndex(cleaned)
	if match == nil {
		return cleaned, ""
	}
	groupText := cleaned[match[2]:match[3]]
	if strings.IndexFunc(groupText, unicode.IsLetter) < 0 {
		return cleaned, ""
	}
	group = strings.Join(releaseTokens(groupText), "")
	if banGroupStopTokens[group] {
		return cleaned, ""
	}
	prefix := strings.TrimSpace(cleaned[:match[0]])
	if prefix != "" && !releaseHasMetadataToken(prefix) {
		return cleaned, ""
	}
	return prefix, group
}

func normalizeReleaseBanKey(value string) string {
	body, _ := cleanBanRelease(value)
	tokens := releaseTokens(body)
	if len(tokens) == 0 {
		return ""
	}
	allCommon := true
	for _, token := range tokens {
		if !banCommonTokens[token] {
			allCommon = false
			break
		}
	}
	if allCommon {
		return ""
	}
	return strings.Join(tokens, "")
}

func releaseBanGroup(value string) string {
	_, group := cleanBanRelease(value)
	return group
}
