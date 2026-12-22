package stremio

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// A more recent copy in watch history takes precedence over catalogue state.
func (u *usenetService) packFor(t target, title string) (savedPack, bool) {
	name := normalizeReleaseTitle(title)
	u.mu.Lock()
	for _, p := range u.history.Packs {
		if p.Kind == t.Kind && p.IMDb == t.IMDb && (p.CompleteSeries || p.Season == t.Season) && normalizeReleaseTitle(p.Release) == name {
			u.mu.Unlock()
			return p, true
		}
	}
	u.mu.Unlock()
	p, ok := u.coveredPack(t)
	return p, ok && normalizeReleaseTitle(p.Release) == name
}

func (u *usenetService) packedEpisode(info choiceInfo) (string, bool) {
	if !info.seasonPack || info.target.Kind != "series" || info.target.IMDb == "" {
		return "", false
	}
	pack, found := u.packFor(info.target, info.title)
	if !found {
		return "", false
	}
	return u.episodeFromPack(pack, info.target.Season, info.target.Episode)
}

var (
	packEpisodeToken   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S0*([0-9]{1,3})[.\s_-]?E0*([0-9]{1,4})((?:[.\s_-]*-[.\s_-]*(?:E0*[0-9]{1,4}|0*[0-9]{1,3})|[.\s_-]*E0*[0-9]{1,4})*)(?:[^a-z0-9]|$)`)
	packEpisodeTail    = regexp.MustCompile(`(?i)(-[.\s_-]*E?|E)0*([0-9]{1,4})`)
	packAlwaysExtraTag = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:samples?|featurettes?)(?:$|[^a-z0-9])`)
	packNamedExtraTag  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:trailers?|extras?)(?:$|[^a-z0-9])`)
)

func isPackExtraDir(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "sample", "samples", "trailer", "trailers", "extra", "extras", "featurette", "featurettes":
		return true
	}
	return false
}

func isPackExtraFile(name, release string, matchStart int) bool {
	stem := strings.TrimSuffix(name, path.Ext(name))
	if packAlwaysExtraTag.MatchString(stem) {
		return true
	}
	if matchStart >= 0 && matchStart <= len(stem) && packNamedExtraTag.MatchString(stem[matchStart:]) {
		return true
	}
	return packNamedExtraTag.MatchString(stem) && !packNamedExtraTag.MatchString(release)
}

func matchPackEpisode(name string, season, episode int) (bool, int) {
	stem := strings.TrimSuffix(name, path.Ext(name))
	for offset := 0; offset < len(stem); {
		loc := packEpisodeToken.FindStringSubmatchIndex(stem[offset:])
		if loc == nil {
			return false, -1
		}
		s, sErr := strconv.Atoi(stem[offset+loc[2] : offset+loc[3]])
		first, eErr := strconv.Atoi(stem[offset+loc[4] : offset+loc[5]])
		tail := stem[offset+loc[6] : offset+loc[7]]
		if sErr == nil && eErr == nil && s == season && episodeRangeContains(first, tail, episode) {
			return true, offset + loc[0]
		}
		next := offset + loc[5]
		if loc[7] > loc[5] {
			next = offset + loc[7]
		}
		if next <= offset {
			next = offset + 1
		}
		offset = next
	}
	return false, -1
}

func episodeRangeContains(first int, tail string, want int) bool {
	if want == first {
		return true
	}
	if tail == "" {
		return false
	}
	for _, match := range packEpisodeTail.FindAllStringSubmatch(tail, -1) {
		sep := strings.ToLower(match[1])
		num, err := strconv.Atoi(match[2])
		if err != nil || num <= first {
			continue
		}
		if strings.HasPrefix(sep, "-") {
			if !strings.Contains(sep, "e") && num-first > 30 {
				continue
			}
			if first <= want && want <= num {
				return true
			}
		} else if want == num {
			return true
		}
	}
	return false
}

// packRootOf returns the release folder (<category>/<release>) that holds a
// prepared file, so sibling episodes are only looked up inside the same pack.
func packRootOf(relative string) (string, bool) {
	parts := strings.Split(strings.Trim(path.Clean(relative), "/"), "/")
	// category, release folder and at least the file itself.
	if len(parts) < 3 || parts[0] == "." || parts[0] == ".." || parts[1] == ".." {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}
