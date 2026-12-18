package stremio

import (
	"regexp"
	"strings"
)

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
