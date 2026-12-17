package newznab

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
)

// These are provider media fields, not guesses from a scene release name.
var mediaAliases = map[string]string{
	"video": "video_codec", "videocodec": "video_codec", "video_codec": "video_codec",
	"audio": "audio_codec", "audiocodec": "audio_codec", "audio_codec": "audio_codec",
	"audiochannels": "audio_channels", "audio_channels": "audio_channels", "channels": "audio_channels",
	"audiolanguage": "audio_languages", "audiolanguages": "audio_languages", "audio_languages": "audio_languages",
	"framerate": "frame_rate", "fps": "frame_rate", "duration": "duration", "runtime": "runtime",
	"container": "container", "format": "container", "hdr": "dynamic_range", "dynamicrange": "dynamic_range",
}

func canonicalMediaValue(name, value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	if name == "video_codec" {
		switch v {
		// MediaInfo codec IDs (treasure-maps) name the same codecs.
		case "h.264", "h264", "x264", "avc", "avc1", "v_mpeg4/iso/avc":
			return "avc"
		case "h.265", "h265", "x265", "hevc", "hev1", "hvc1", "v_mpegh/iso/hevc":
			return "hevc"
		case "av1", "av01", "v_av1":
			return "av1"
		}
	}
	if name == "frame_rate" {
		return strings.TrimSpace(strings.TrimSuffix(v, "fps"))
	}
	if name == "audio_codec" {
		switch v {
		case "ac-3", "ac3":
			return "ac3"
		case "e-ac-3", "eac3", "dd+":
			return "eac3"
		case "dts-hd ma", "dts-hd master audio":
			return "dts_hd_ma"
		case "mlp fba", "truehd":
			return "truehd"
		}
	}
	return v
}

// MediaInfoFields accepts only explicit key/value fields from a provider NFO.
// Language lines are interpreted within MediaInfo Audio/Text sections, never
// across sections. General language tags and narrative prose are ignored.
func MediaInfoFields(body []byte) []releases.RawField {
	text, ok := nfoText(body)
	if !ok {
		return nil
	}
	section := ""
	fields := []releases.RawField{}
	add := func(name, value string) {
		if len(fields) < 256 && len(value) <= 500 {
			fields = append(fields, releases.RawField{Name: name, Namespace: "provider:nfo", Value: SanitizeProviderValue(value), Ordinal: len(fields)})
		}
	}
	heading := regexp.MustCompile(`(?i)^(general|video|audio|text|menu)(?:\s*#\s*\d+)?$`)
	for _, line := range strings.Split(text, "\n") {
		line = nfoLine(strings.TrimSpace(line))
		if match := heading.FindStringSubmatch(line); len(match) > 0 {
			section = strings.ToLower(match[1])
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if match := nfoSceneSubtitle.FindStringSubmatch(line); match != nil && strings.ToLower(strings.TrimSpace(key)) != "language" {
			// Release-group layout: "SUBTiTLES....: DANISH, FINNISH".
			if languages, _, _ := nfoLanguageList(match[2]); len(languages) > 0 {
				add("subtitles", strings.Join(languages, ","))
			}
			continue
		}
		if section != "text" && section != "menu" && strings.EqualFold(strings.Trim(strings.TrimSpace(key), "._ "), "audio") {
			// Release-group layout: "AUDiO..........: German E-AC3 5.1 640 kb/s".
			for _, language := range nfoLeadingLanguages(value) {
				add("audiolanguage", language)
			}
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch key {
		case "subtitles", "subtitle languages", "subs":
			add("subtitles", value)
		case "language":
			if section == "text" {
				add("subtitles", value)
			} else if section == "audio" {
				add("audiolanguage", value)
			}
		case "format":
			if section == "video" {
				add("videocodec", value)
			} else if section == "audio" {
				add("audiocodec", value)
			} else if section == "general" {
				add("container", value)
			}
		case "channel(s)":
			if section == "audio" {
				add("audiochannels", value)
			}
		case "frame rate":
			if section == "video" {
				add("framerate", value)
			}
		case "duration":
			if section == "general" {
				add("duration", value)
			}
		case "hdr format":
			if section == "video" {
				add("hdr", value)
			}
		}
	}
	return fields
}

// InspectMedia retrieves optional provider details followed by an advertised NFO
// when details still omit subtitles. It uses the same durable query budget.
func (c *Client) InspectMedia(ctx context.Context, o releases.Observation) (releases.Observation, error) {
	if detailsRedundant(c.config.BaseURL) {
		// The measured search answer already carries every field this
		// provider's details endpoint returns. Skip the extra query; a
		// caller may still fetch the advertised NFO afterwards.
		return o, nil
	}
	native, err := RetrievalID(o.NativeGUID, c.config.BaseURL)
	if err != nil {
		return o, err
	}
	var detail []releases.Observation
	_, err = c.request(ctx, indexers.WorkloadInteractive, []Param{{Name: "t", Value: "details"}, {Name: "id", Value: native}}, c.bodyLimit, func(body []byte) (indexers.Outcome, error) {
		var e error
		detail, e = ParseSearch(body, c.config.IndexerID, "details", time.Now().UTC())
		if e != nil {
			return validationFailureOutcome(e), e
		}
		return indexers.OutcomeSuccess, nil
	})
	if err != nil {
		return o, err
	}
	for _, d := range detail {
		dn, e := RetrievalID(d.NativeGUID, c.config.BaseURL)
		if e != nil || dn != native {
			continue
		}
		// Preserve the original exact search locator and append additional evidence.
		for _, f := range d.Fields {
			f.Ordinal = len(o.Fields)
			o.Fields = append(o.Fields, f)
		}
	}
	o.Facts = normalizeFacts(o.Fields, time.Now().UTC())
	return SanitizeObservationWithCredential(o, c.config.APIKey), nil
}

// detailsRedundant reports whether a provider's measured t=details answer
// adds nothing beyond its search answer. DrunkenSlug, NZBFinder and NZBgeek
// were measured (2026-11-05) to return the same attributes in details as in
// search, so the extra query is skipped. Match the configured endpoint
// exactly, never the integration name or a release-supplied URL.
func detailsRedundant(configuredBaseURL string) bool {
	return exactNewznabAPIEndpoint(configuredBaseURL, "drunkenslug.com") ||
		exactNewznabAPIEndpoint(configuredBaseURL, "nzbfinder.ws") ||
		exactNewznabAPIEndpoint(configuredBaseURL, "api.nzbgeek.info")
}

func (c *Client) InspectNFO(ctx context.Context, o releases.Observation) (releases.Observation, error) {
	body, err := c.InspectAdvertisedNFO(ctx, o)
	if errors.Is(err, ErrNFOUnavailable) {
		return o, nil
	}
	if err != nil {
		return o, err
	}
	for _, f := range MediaInfoFields(body) {
		f.Ordinal = len(o.Fields)
		o.Fields = append(o.Fields, f)
	}
	o.Facts = normalizeFacts(o.Fields, time.Now().UTC())
	return SanitizeObservationWithCredential(o, c.config.APIKey), nil
}

// Provider APIs often use display names or ISO-639-2 instead of two-letter tags.
func canonicalProviderLanguage(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	aliases := map[string]string{"english": "en", "eng": "en", "swedish": "sv", "swe": "sv", "norwegian": "no", "nor": "no", "nob": "nb", "nno": "nn", "finnish": "fi", "fin": "fi", "german": "de", "deu": "de", "ger": "de", "french": "fr", "fra": "fr", "fre": "fr", "spanish": "es", "spa": "es", "italian": "it", "ita": "it", "portuguese": "pt", "por": "pt", "dutch": "nl", "nld": "nl", "dut": "nl", "polish": "pl", "pol": "pl", "japanese": "ja", "jpn": "ja", "korean": "ko", "kor": "ko", "chinese": "zh", "zho": "zh", "chi": "zh", "arabic": "ar", "ara": "ar", "russian": "ru", "rus": "ru", "turkish": "tr", "tur": "tr", "czech": "cs", "ces": "cs", "cze": "cs", "greek": "el", "ell": "el", "gre": "el", "hungarian": "hu", "hun": "hu", "romanian": "ro", "ron": "ro", "rum": "ro", "ukrainian": "uk", "ukr": "uk", "hindi": "hi", "hin": "hi"}
	if mapped, ok := aliases[value]; ok {
		return mapped, true
	}
	return subtitles.CanonicalLanguage(value)
}

func splitProviderLanguages(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '/' || r == '|' || r == ' ' || r == '\t'
	})
}

// providerLanguages returns the reliable canonical languages in a provider
// list such as "English (United States),German (Germany)" or "bg-BG, Danish".
func providerLanguages(value string) []string {
	out := []string{}
	for _, token := range splitProviderLanguages(value) {
		if canonical, reliable := canonicalProviderLanguage(token); reliable {
			// "en-us" and "bg-bg" are the same language as "en" and "bg".
			if base, _, regional := strings.Cut(canonical, "-"); regional && len(base) >= 2 && len(base) <= 3 {
				canonical = base
			}
			out = append(out, canonical)
		}
	}
	return out
}

// languagesOnly is true when an attribute holds a language list rather than a
// codec: every word is a language or a parenthesised region/qualifier.
func languagesOnly(value string) bool {
	found := false
	for _, token := range splitProviderLanguages(value) {
		if _, reliable := canonicalProviderLanguage(token); reliable {
			found = true
			continue
		}
		if strings.HasPrefix(token, "(") || strings.HasSuffix(token, ")") {
			continue
		}
		return false
	}
	return found
}

var audioCodecChannels = regexp.MustCompile(`^\s*([A-Za-z][A-Za-z0-9 .:+-]*?)\s+([1-9][0-9]?)\s*$`)

// splitAudioCodecChannels reads "E-AC-3 6" as codec E-AC-3 with 6 channels.
func splitAudioCodecChannels(value string) (string, string, bool) {
	match := audioCodecChannels.FindStringSubmatch(value)
	if match == nil {
		return "", "", false
	}
	return match[1], match[2] + " channels", true
}

// nfoLeadingLanguages reads the language words that open a release-group
// audio line ("German E-AC3", "GER/ENG DTS") and stops at the first other
// word, so "HE-AAC 5.1", "PL2" and "DD5.1 English" name no language.
func nfoLeadingLanguages(value string) []string {
	languages := []string{}
	for _, token := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '/' || r == ',' || r == '+' || r == '&'
	}) {
		language, ok := nfoLanguageNames[strings.ToLower(token)]
		if !ok || !nfoLanguageWord.MatchString(token) || nfoLanguageWord.FindString(token) != token {
			break
		}
		if !slices.Contains(languages, language) {
			languages = append(languages, language)
		}
	}
	return languages
}
