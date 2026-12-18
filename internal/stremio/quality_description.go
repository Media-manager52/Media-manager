package stremio

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func (u *usenetService) releaseStream(r usenetRelease, role cardRole) map[string]any {
	// The indexer's size is the whole NZB (par2 and yEnc overhead included).
	// Once a release is prepared its real file size is known.
	size, _ := strconv.ParseInt(r.value("size"), 10, 64)
	if real := u.preparedSize(r.Title); real > 0 {
		size = real
	}
	card := streamCard{compact: u.a.cfg.ReadyFirst, release: r, role: role, ready: u.isPrepared(r.Title), kids: u.a.cfg.KidsMode, size: size}
	hints := map[string]any{"notWebReady": true, "filename": r.Title + ".mkv"}
	if size > 0 {
		hints["videoSize"] = size
	}
	if group := releaseBingeGroup(r); group != "" {
		hints["bingeGroup"] = group
	}
	return map[string]any{"name": card.name(), "title": card.text(), "url": u.a.baseURL() + "/usenet/" + url.PathEscape(r.ID), "behaviorHints": hints}
}
func releaseDetail(field, value string) string {
	if field == "frame_rate" {
		parts := strings.Fields(value)
		if len(parts) > 0 {
			if rate, err := strconv.ParseFloat(parts[0], 64); err == nil {
				return fmt.Sprintf("%.2f FPS", rate)
			}
		}
	}
	if field == "duration" {
		return strings.TrimSpace(value)
	}
	labels := map[string]string{
		"bluray": "BluRay", "webdl": "WEB-DL", "webrip": "WEBRip", "hdtv": "HDTV", "remux": "REMUX",
		"avc": "AVC", "hevc": "HEVC", "av1": "AV1", "ac3": "AC3", "eac3": "EAC3", "eac3_atmos": "EAC3 Atmos",
		"truehd": "TrueHD", "truehd_atmos": "TrueHD Atmos", "dts": "DTS", "dts_hd": "DTS-HD", "dts_hd_ma": "DTS-HD MA",
		"dts_x": "DTS:X", "aac": "AAC", "flac": "FLAC", "opus": "Opus", "mp3": "MP3", "lpcm": "LPCM", "pcm": "PCM",
		"hdr": "HDR", "hdr10plus": "HDR10+", "dolby_vision": "Dolby Vision",
	}
	parts := strings.Split(value, " / ")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.ToLower(strings.TrimSpace(part))
		if field == "video_codec" {
			switch {
			case strings.Contains(part, "av1"):
				part = "av1"
			case strings.Contains(part, "hevc") || strings.Contains(part, "h265") || strings.Contains(part, "h.265"):
				part = "hevc"
			case strings.Contains(part, "avc") || strings.Contains(part, "h264") || strings.Contains(part, "h.264"):
				part = "avc"
			}
		}
		if label := labels[part]; label != "" {
			out = append(out, label)
			continue
		}
		if field == "audio_codec" {
			// Providers sometimes put a language code in the audio field.
			continue
		}
		if field == "audio_channels" {
			if strings.HasSuffix(part, " channels") {
				out = append(out, channelLayout(part))
			}
			continue
		}
		out = append(out, strings.ToUpper(part))
	}
	return strings.Join(out, " / ")
}
func channelLayout(value string) string {
	n, _ := strconv.Atoi(strings.TrimSuffix(value, " channels"))
	switch n {
	case 1:
		return "1.0"
	case 2:
		return "2.0"
	case 6:
		return "5.1"
	case 8:
		return "7.1"
	}
	return value
}

func languageNames(values []string) string {
	names := map[string]string{
		"af": "Afrikaans", "ar": "Arabic", "bg": "Bulgarian", "bn": "Bengali", "bs": "Bosnian", "ca": "Catalan",
		"cs": "Czech", "cze": "Czech", "ces": "Czech", "da": "Danish", "dan": "Danish", "dansk": "Danish",
		"de": "German", "deu": "German", "ger": "German", "el": "Greek", "ell": "Greek", "gre": "Greek",
		"en": "English", "eng": "English", "es": "Spanish", "spa": "Spanish", "et": "Estonian", "ekk": "Estonian", "est": "Estonian",
		"fa": "Persian", "fi": "Finnish", "fin": "Finnish", "fr": "French", "fra": "French", "fre": "French",
		"he": "Hebrew", "hi": "Hindi", "hr": "Croatian", "hu": "Hungarian", "hun": "Hungarian", "id": "Indonesian",
		"is": "Icelandic", "it": "Italian", "ita": "Italian", "ja": "Japanese", "jpn": "Japanese", "ko": "Korean", "kor": "Korean",
		"lt": "Lithuanian", "lit": "Lithuanian", "lv": "Latvian", "lvs": "Latvian", "lav": "Latvian", "mk": "Macedonian",
		"ml": "Malayalam", "ms": "Malay", "nl": "Dutch", "nld": "Dutch", "dut": "Dutch", "no": "Norwegian",
		"nb": "Norwegian", "nno": "Norwegian", "nob": "Norwegian", "nor": "Norwegian", "pl": "Polish", "pol": "Polish",
		"pt": "Portuguese", "por": "Portuguese", "ro": "Romanian", "ron": "Romanian", "rum": "Romanian", "ru": "Russian", "rus": "Russian",
		"sk": "Slovak", "sl": "Slovenian", "sq": "Albanian", "sr": "Serbian", "sv": "Swedish", "swe": "Swedish",
		"sw": "Swahili", "ta": "Tamil", "te": "Telugu", "th": "Thai", "tr": "Turkish", "tur": "Turkish",
		"uk": "Ukrainian", "ukr": "Ukrainian", "ur": "Urdu", "vi": "Vietnamese", "zh": "Chinese", "zho": "Chinese", "chi": "Chinese",
		"none": "None",
	}
	flat := []string{}
	for _, value := range values {
		flat = append(flat, strings.FieldsFunc(value, func(character rune) bool {
			return character == ',' || character == '/' || character == ';' || character == '|'
		})...)
	}
	out := []string{}
	seen := map[string]bool{}
	for _, v := range flat {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		name := names[v]
		if name == "" {
			name = names[strings.SplitN(v, "-", 2)[0]]
		}
		if name == "" {
			name = strings.ToUpper(v[:1]) + v[1:]
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}
