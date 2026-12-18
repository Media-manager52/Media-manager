package stremio

import (
	"strings"
)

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
