package stremio

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Release quality: how a release is ranked, described and labelled on a
// stream card, from Media Manager's facts and the release name.

func (r usenetRelease) values(name string) []string {
	for _, f := range r.Facts {
		if f.Name == name && (f.State == "observed" || f.State == "inferred") {
			return f.Values
		}
	}
	return nil
}
func (r usenetRelease) value(name string) string { return strings.Join(r.values(name), " / ") }
func (r usenetRelease) subtitleLabel() string {
	if isMeasured(r) {
		// The file's embedded subtitles were read: a name tag such as
		// NORDiC no longer counts, and none means none.
		if hasDanish(r.values("subtitle_languages")) {
			return "🇩🇰 Danish subtitles · Verified"
		}
		return "Danish subtitles · Not listed by indexer"
	}
	observedWithoutDanish := false
	for _, f := range r.Facts {
		if f.Name != "subtitle_languages" {
			continue
		}
		if f.State == "conflicting" {
			return "Danish subtitles · Conflicting information"
		}
		for _, v := range f.Values {
			if v == "da" {
				if f.State == "observed" {
					return "🇩🇰 Danish subtitles · Indexer reported"
				}
				if f.State == "inferred" {
					return "🇩🇰 Danish subtitles · Release tag"
				}
			}
		}
		if f.State == "observed" && len(f.Values) > 0 {
			observedWithoutDanish = true
		}
	}
	// NORDiC/NorTekst/DANSUB are scene release tags, not inspected tracks.
	// They are useful evidence, but are deliberately labelled as a release tag.
	if hasDanishSubtitleTag(r.Title) {
		return "🇩🇰 Danish subtitles · Release tag"
	}
	if observedWithoutDanish {
		return "Danish subtitles · Not listed by indexer"
	}
	return "Danish subtitles · Unknown"
}

var danishSubtitleTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(nordic|nortekst|norvid|dansub|dansk|dksubs|dan-sub)(?:[.\s_-]|$)`)
var danishExactTag = regexp.MustCompile(`(?:^|[.\s_-])(?:DANiSH|DANISH)(?:[.\s_-]|$)`)

func hasDanishSubtitleTag(title string) bool {
	// Match scene-style tokens such as .NORDiC. or .DANSUB., not an ordinary
	// word in a title like "The Danish Girl". OldBoys labels its uploads with
	// the deliberately mixed-case DANiSH token.
	return danishSubtitleTag.MatchString(title) || danishExactTag.MatchString(title)
}

// notePreparedSize remembers the size of a prepared file seen on the mount.
func (u *usenetService) notePreparedSize(prepared string, size int64) {
	if size <= 0 {
		return
	}
	u.mu.Lock()
	u.preparedSizes[prepared] = size
	u.mu.Unlock()
}

// preparedSize is the real file size of a prepared release, or 0 while it is
// unknown. An unknown size is measured in the background, so a stream list
// never waits on the AltMount mount.
func (u *usenetService) preparedSize(title string) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	raw, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	if !ok {
		return 0
	}
	prepared, ok := preparedPath(raw)
	if !ok {
		return 0
	}
	if size, ok := u.preparedSizes[prepared]; ok {
		return size
	}
	if _, busy := u.sizing[prepared]; !busy {
		u.sizeToken++
		token := u.sizeToken
		u.sizing[prepared] = token
		go u.measurePrepared(prepared, token)
	}
	return 0
}

func (u *usenetService) measurePrepared(prepared string, token uint64) {
	defer u.finishPreparedMeasurement(prepared, token)
	full, err := containedPath(u.a.cfg.AltMountRoot, strings.TrimPrefix(prepared, "/"))
	if err != nil {
		return
	}
	if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
		u.storePreparedMeasurement(prepared, token, info.Size())
	}
}

func (u *usenetService) finishPreparedMeasurement(prepared string, token uint64) {
	u.mu.Lock()
	if u.sizing[prepared] == token {
		delete(u.sizing, prepared)
	}
	u.mu.Unlock()
}

func (u *usenetService) storePreparedMeasurement(prepared string, token uint64, size int64) bool {
	if size <= 0 {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sizing[prepared] != token {
		return false
	}
	u.preparedSizes[prepared] = size
	return true
}

func (u *usenetService) isPrepared(title string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	return ok
}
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

func hasHDR10Plus(r usenetRelease) bool {
	dynamic := strings.ToLower(r.value("dynamic_range"))
	title := strings.ToLower(r.Title)
	return strings.Contains(dynamic, "hdr10plus") || strings.Contains(title, "hdr10+") || strings.Contains(title, "hdr10plus")
}

func hasHDR(r usenetRelease) bool {
	return strings.Contains(strings.ToLower(r.value("dynamic_range")), "hdr") || hdrTag.MatchString(r.Title)
}

func hasHLG(r usenetRelease) bool {
	dynamic := strings.ToLower(r.value("dynamic_range"))
	return strings.Contains(dynamic, "hlg") || hlgTag.MatchString(r.Title)
}

func titleSourceRank(title string) int {
	t := strings.ToLower(title)
	if camTag.MatchString(t) {
		return 0
	}
	switch {
	case strings.Contains(t, "remux"):
		return 6
	case strings.Contains(t, "bluray"), strings.Contains(t, "blu-ray"), strings.Contains(t, "bdrip"), strings.Contains(t, "brrip"):
		return 5
	case strings.Contains(t, "webdl"), strings.Contains(t, "web-dl"):
		return 4
	case strings.Contains(t, "webrip"), strings.Contains(t, "web-rip"), strings.Contains(t, "hdrip"):
		return 3
	case strings.Contains(t, "hdtv"):
		return 2
	case strings.Contains(t, "dvdrip"):
		return 1
	case webTag.MatchString(t):
		return 4
	}
	return 0
}

func sourceRankFromValue(value string) int {
	value = strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(value, "remux"):
		return 6
	case strings.Contains(value, "bluray"):
		return 5
	case strings.Contains(value, "webdl"):
		return 4
	case strings.Contains(value, "webrip"):
		return 3
	case strings.Contains(value, "hdtv"):
		return 2
	}
	return 0
}

var audioRankReplacer = strings.NewReplacer(".", " ", "_", " ", "-", " ")

func audioRankFromValue(value string) int {
	value = strings.ToLower(strings.TrimSpace(value))
	value = audioRankReplacer.Replace(value)
	switch {
	case strings.Contains(value, "truehd_atmos"), strings.Contains(value, "truehd atmos"), strings.Contains(value, "dts_x"), strings.Contains(value, "dts-x"), strings.Contains(value, "dts x"), strings.Contains(value, "dts:x"):
		return 8
	case strings.Contains(value, "truehd"), strings.Contains(value, "dts_hd_ma"), strings.Contains(value, "dts-hd.ma"), strings.Contains(value, "dts-hd ma"), strings.Contains(value, "dts hd ma"), strings.Contains(value, "dtshdma"):
		return 7
	case strings.Contains(value, "dts_hd"), strings.Contains(value, "dts-hd"), strings.Contains(value, "dts hd"):
		return 6
	case strings.Contains(value, "eac3_atmos"), strings.Contains(value, "eac3 atmos"), strings.Contains(value, "ddp atmos"), strings.Contains(value, "dd+ atmos"):
		return 6
	case strings.Contains(value, "dts"):
		return 5
	case strings.Contains(value, "eac3"), strings.Contains(value, "ddp"), strings.Contains(value, "dd+"):
		return 4
	case strings.Contains(value, "ac3"), strings.Contains(value, " dd "), strings.Contains(value, "dd5"), strings.Contains(value, "dd2"):
		return 3
	case strings.Contains(value, "flac"):
		return 6
	case strings.Contains(value, "lpcm"), strings.Contains(value, "pcm"):
		return 5
	case strings.Contains(value, "aac"), strings.Contains(value, "opus"):
		return 2
	}
	return 0
}

func titleAudioRank(title string) int {
	t := strings.ToLower(title)
	rank := audioRankFromValue(t)
	if rank == 0 && strings.Contains(t, "atmos") {
		rank = 6
	}
	return rank
}

func channelsScore(value string) int {
	value = strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(value, "7.1.4"):
		return 3
	case strings.Contains(value, "7.1"):
		return 2
	case strings.Contains(value, "5.1"):
		return 1
	case strings.Contains(value, "6 channels"), strings.Contains(value, "6ch"):
		return 1
	case strings.Contains(value, "8 channels"), strings.Contains(value, "8ch"):
		return 2
	}
	return 0
}

// channelsTag finds 7.1.4 / 7.1 / 5.1 / 2.0 without reading a year followed
// by a resolution ("2015.1080p") as 5.1.
var channelsTag = regexp.MustCompile(`(?:^|[^0-9])([257])[. ]([01])(?:\.4)?(?:[^0-9]|$)`)

func titleChannelsLabel(title string) string {
	t := strings.ToLower(title)
	if strings.Contains(t, "7.1.4") {
		return "7.1.4"
	}
	best := ""
	for _, m := range channelsTag.FindAllStringSubmatch(t, -1) {
		layout := m[1] + "." + m[2]
		switch layout {
		case "7.1":
			return "7.1"
		case "5.1":
			best = "5.1"
		}
	}
	return best
}

func titleAudioLabel(title string) string {
	t := strings.ToLower(title)
	switch {
	case strings.Contains(t, "truehd") && strings.Contains(t, "atmos"):
		return "TrueHD Atmos"
	case strings.Contains(t, "truehd"):
		return "TrueHD"
	case strings.Contains(t, "dts.x"), strings.Contains(t, "dts-x"), strings.Contains(t, "dts:x"), strings.Contains(t, "dts x"):
		return "DTS:X"
	case strings.Contains(t, "dts-hd.ma"), strings.Contains(t, "dts-hd ma"), strings.Contains(t, "dtshdma"):
		return "DTS-HD MA"
	case strings.Contains(t, "dts-hd"), strings.Contains(t, "dts.hd"):
		return "DTS-HD"
	case strings.Contains(t, "eac3"), strings.Contains(t, "ddp"), strings.Contains(t, "dd+"):
		return "EAC3"
	case strings.Contains(t, "dts"):
		return "DTS"
	case strings.Contains(t, "ac3"), strings.Contains(t, " dd "), strings.Contains(t, "dd5"), strings.Contains(t, "dd2"):
		return "AC3"
	case strings.Contains(t, "flac"):
		return "FLAC"
	case strings.Contains(t, "aac"):
		return "AAC"
	case strings.Contains(t, "opus"):
		return "Opus"
	}
	return ""
}

type releaseQuality struct {
	resolution int
	source     int
	dynamic    int
	audio      int
	bitrate    float64
	size       int64
}

func resolutionRank(resolution string) int {
	switch resolution {
	case "2160p":
		return 6
	case "1440p":
		return 5
	case "1080p":
		return 4
	case "720p":
		return 3
	case "576p":
		return 2
	case "480p":
		return 1
	}
	return 0
}

func qualityOrder(r usenetRelease) releaseQuality {
	q := releaseQuality{size: func() int64 { n, _ := strconv.ParseInt(r.value("size"), 10, 64); return n }()}
	q.resolution = resolutionRank(qualityFromFacts(r))
	title := strings.ToLower(r.Title)
	q.source = max(sourceRankFromValue(r.value("source")), titleSourceRank(title))
	// A CAM/TS copy must not outrank a real BluRay/WEB-DL just because its
	// filename says 2160p.
	if camTag.MatchString(title) {
		q.resolution, q.source = 0, 0
	}
	switch {
	case hasDolbyVision(r):
		q.dynamic = 3
	case hasHDR10Plus(r):
		q.dynamic = 2
	case hasHDR(r) || hasHLG(r):
		q.dynamic = 1
	}
	q.audio = max(audioRankFromValue(r.value("audio_codec")), titleAudioRank(title))
	q.audio += max(channelsScore(r.value("audio_channels")), channelsScore(titleChannelsLabel(title)))
	q.bitrate = releaseBitrate(r)
	return q
}

func compareQualityCore(a, b releaseQuality) int {
	if a.resolution != b.resolution {
		return compareInt(a.resolution, b.resolution)
	}
	if a.source != b.source {
		return compareInt(a.source, b.source)
	}
	if a.dynamic != b.dynamic {
		return compareInt(a.dynamic, b.dynamic)
	}
	if a.audio != b.audio {
		return compareInt(a.audio, b.audio)
	}
	return 0
}

func compareQuality(a, b releaseQuality) int {
	if cmp := compareQualityCore(a, b); cmp != 0 {
		return cmp
	}
	if a.bitrate != b.bitrate {
		if a.bitrate > b.bitrate {
			return 1
		}
		return -1
	}
	if a.size != b.size {
		if a.size > b.size {
			return 1
		}
		return -1
	}
	return 0
}

func compareInt(a, b int) int {
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

func releaseBitrate(r usenetRelease) float64 {
	if raw := strings.TrimSpace(r.value("bitrate")); raw != "" {
		fields := strings.Fields(raw)
		if len(fields) > 0 {
			if value, err := strconv.ParseFloat(fields[0], 64); err == nil && value > 0 {
				if value < 1000 {
					return value * 1e6
				}
				return value
			}
		}
	}
	size, _ := strconv.ParseInt(r.value("size"), 10, 64)
	seconds := durationSeconds(r.value("duration"))
	if size <= 0 || seconds <= 0 {
		return 0
	}
	return float64(size) * 8 / seconds
}

func durationSeconds(raw string) float64 {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0
	}
	if strings.Contains(raw, ":") {
		parts := strings.Split(raw, ":")
		if len(parts) == 3 {
			h, _ := strconv.ParseFloat(parts[0], 64)
			m, _ := strconv.ParseFloat(parts[1], 64)
			s, _ := strconv.ParseFloat(parts[2], 64)
			return h*3600 + m*60 + s
		}
	}
	number := ""
	for _, token := range strings.Fields(raw) {
		if _, err := strconv.ParseFloat(token, 64); err == nil {
			number = token
			break
		}
	}
	value, _ := strconv.ParseFloat(number, 64)
	if value <= 0 {
		return 0
	}
	if strings.Contains(raw, "h") {
		seconds := value * 3600
		if index := strings.Index(raw, "h"); index >= 0 {
			rest := strings.TrimSpace(raw[index+1:])
			rest = strings.TrimSuffix(rest, "min")
			if minutes, err := strconv.ParseFloat(strings.TrimSpace(rest), 64); err == nil {
				seconds += minutes * 60
			}
		}
		return seconds
	}
	return value * 60
}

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
