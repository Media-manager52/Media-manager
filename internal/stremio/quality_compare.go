package stremio

import (
	"strconv"
	"strings"
)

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
	case "720p", "1080i":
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
	if cinemaCopy(title) {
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
