package stremio

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Exploring: an upload whose name gives no hint of Danish speech still has
// it surprisingly often. Measured on production (2026-12-14, 223 such
// uploads): 24 % had Danish speech, 37 % of the 1080p ones, but only 5 % of
// 2160p ones. Danish films and Nordic Blu-ray releases of animated films
// (Shrek, Encanto) were typical. So when a film has no promising upload, the
// night run measures one such upload per film, within a nightly budget, the
// most likely kind first and, among equally ranked uploads, release groups
// with a good measured Danish-audio record. Nothing about language rules
// changes: the measurement decides, exactly as for every other upload.

// premeasureExplorePerRun is how many such uploads one night run measures.
const premeasureExplorePerRun = 40

// A release group earns a place before equally ranked uploads when at least
// two uploads from it were measured and at least half had Danish audio.
const exploreGroupMinMeasurements = 2

// formatSuffixes are release-format words after a "-" that are not release
// groups (for example WEB-DL and Blu-Ray), matching insights grouping.
var formatSuffixes = map[string]bool{
	"dl": true, "ray": true, "rip": true, "web": true, "webdl": true, "webrip": true,
	"bluray": true, "bdrip": true, "brrip": true, "hdrip": true, "hdtv": true,
	"remux": true, "x264": true, "x265": true, "h264": true, "h265": true,
	"hevc": true, "av1": true, "aac": true, "ac3": true, "dts": true,
	"proper": true, "repack": true, "internal": true,
}

var (
	exploreRetail = regexp.MustCompile(`(?i)\bretail\b|dksub`)
	exploreBluRay = regexp.MustCompile(`(?i)blu-?ray|bdrip|brrip`)
	exploreWeb    = regexp.MustCompile(`(?i)\bweb`)
)

// exploreRank orders uploads without a Danish hint by how often they turned
// out to have Danish speech: retail/DK-subtitled first, then Blu-ray, then
// web; 1080p before 720p. Among equally ranked uploads, a release group with
// a good measured Danish-audio record (danishGroups) goes first. ok is false
// for kinds that almost never have it (2160p, Dolby Vision, unknown
// resolution).
func exploreRank(r usenetRelease, danishGroups map[string]bool) (rank [3]int, ok bool) {
	resolution := premeasureResolutionRank(r)
	if resolution != 0 && resolution != 2 { // 1080p or 720p without Dolby Vision
		return rank, false
	}
	source := 3
	switch {
	case exploreRetail.MatchString(r.Title):
		source = 0
	case exploreBluRay.MatchString(r.Title):
		source = 1
	case exploreWeb.MatchString(r.Title):
		source = 2
	}
	group := 1
	if name := exploreReleaseGroup(r.Title); name != "" && danishGroups[name] {
		group = 0
	}
	return [3]int{source, resolution, group}, true
}

// exploreReleaseGroup is the text after the last "-" of a release title,
// lowercased and alphanumeric only, matching how the measured insights group
// titles; "" when there is no group.
func exploreReleaseGroup(title string) string {
	index := strings.LastIndex(title, "-")
	if index < 0 {
		return ""
	}
	group := normalizeExploreGroup(title[index+1:])
	if group == "" || isExploreFormatSuffix(group) {
		return ""
	}
	return group
}

func isExploreFormatSuffix(group string) bool {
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

func normalizeExploreGroup(value string) string {
	var group strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			group.WriteRune(r)
		}
	}
	return group.String()
}

// loadExploreGroups reads the measured release groups once per premeasure
// run through the optional backend. Groups need at least two measurements
// and Danish audio in at least half of them. A nil backend or a failed read
// returns nil, which keeps today's exploring order.
func (a *addon) loadExploreGroups(ctx context.Context) map[string]bool {
	if a == nil || a.insights == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	insights, err := a.insights.MeasurementInsights(ctx)
	if err != nil {
		logf("premeasure: could not load measured release groups: %v", err)
		return nil
	}
	groups := map[string]bool{}
	for _, group := range insights.Groups {
		name := normalizeExploreGroup(group.Name)
		if name == "" || group.Measured < exploreGroupMinMeasurements || group.DanishAudio*2 < group.Measured {
			continue
		}
		groups[name] = true
	}
	if len(groups) == 0 {
		return nil
	}
	return groups
}

// pickExploreCandidate is the most likely upload without a Danish hint that
// may be prepared now (honouring the viewers' reserve of grabs).
func (u *usenetService) pickExploreCandidate(t target, entries []streamEntry, tried map[string]bool) (premeasureCandidate, bool) {
	var best, previous premeasureCandidate
	var oldKey [5]int
	var bestKey [7]int
	found := false
	for position, entry := range entries {
		r := entry.release
		if releaseBannedFor(t, r.Title) || releaseFailedFor(t, r.Title) || isMeasured(r) || premeasureTier(r, false) != 0 || tried[normalizeReleaseTitle(r.Title)] || isPackEntry(entry) || fightPart(r.Title) > 1 || u.onMount(t, entry, true) {
			continue
		}
		rank, ok := exploreRank(r, u.exploreGroups)
		if !ok {
			continue
		}
		id, usable := u.measurableCopy(t, r, true)
		if !usable {
			continue
		}
		// 2 - reliability puts a preferred group (+1) before neutral (0)
		// and a demoted group (-1) last, without overriding source/resolution.
		p := u.selectionForecast(t, r, id, false)
		cached := u.listedChoice(id).cached || (id == r.ID && r.Cached)
		key := [7]int{-p.priority(true), cacheOrder(cached), rank[0], rank[1], rank[2], 2 - reliabilityRankFor(u.exploreReliability, r.Title), position}
		if !found || lessKey(key[2:], oldKey[:]) {
			previous = premeasureCandidate{entry: entry, id: id}
			copy(oldKey[:], key[2:])
		}
		if !found || lessKey(key[:], bestKey[:]) {
			best, bestKey, found = premeasureCandidate{entry: entry, id: id}, key, true
		}
	}
	return u.compareExplore(best, previous), found
}

// takeExplore uses one of tonight's exploring measurements.
func (u *usenetService) takeExplore() bool {
	for {
		left := u.exploreLeft.Load()
		if left <= 0 {
			return false
		}
		if u.exploreLeft.CompareAndSwap(left, left-1) {
			return true
		}
	}
}
