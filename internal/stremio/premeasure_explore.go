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
	return normalizeExploreGroup(title[index+1:])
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
	var best premeasureCandidate
	var bestKey [4]int
	found := false
	for position, entry := range entries {
		r := entry.release
		if isMeasured(r) || premeasureTier(r, false) != 0 || tried[normalizeReleaseTitle(r.Title)] || isPackEntry(entry) || fightPart(r.Title) > 1 || u.onMount(t, entry, true) {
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
		key := [4]int{rank[0], rank[1], rank[2], position}
		if !found || lessKey(key[:], bestKey[:]) {
			best, bestKey, found = premeasureCandidate{entry: entry, id: id}, key, true
		}
	}
	return best, found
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
