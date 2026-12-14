package stremio

import (
	"regexp"
)

// Exploring: an upload whose name gives no hint of Danish speech still has
// it surprisingly often. Measured on production (2026-12-14, 223 such
// uploads): 24 % had Danish speech, 37 % of the 1080p ones, but only 5 % of
// 2160p ones. Danish films and Nordic Blu-ray releases of animated films
// (Shrek, Encanto) were typical. So when a film has no promising upload, the
// night run measures one such upload per film, within a nightly budget, and
// the most likely kind first. Nothing about language rules changes: the
// measurement decides, exactly as for every other upload.

// premeasureExplorePerRun is how many such uploads one night run measures.
const premeasureExplorePerRun = 40

var (
	exploreRetail = regexp.MustCompile(`(?i)\bretail\b|dksub`)
	exploreBluRay = regexp.MustCompile(`(?i)blu-?ray|bdrip|brrip`)
	exploreWeb    = regexp.MustCompile(`(?i)\bweb`)
)

// exploreRank orders uploads without a Danish hint by how often they turned
// out to have Danish speech: retail/DK-subtitled first, then Blu-ray, then
// web; 1080p before 720p. ok is false for kinds that almost never have it
// (2160p, Dolby Vision, unknown resolution).
func exploreRank(r usenetRelease) (rank [2]int, ok bool) {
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
	return [2]int{source, resolution}, true
}

// pickExploreCandidate is the most likely upload without a Danish hint that
// may be prepared now (honouring the viewers' reserve of grabs).
func (u *usenetService) pickExploreCandidate(t target, entries []streamEntry, tried map[string]bool) (premeasureCandidate, bool) {
	var best premeasureCandidate
	var bestKey [3]int
	found := false
	for position, entry := range entries {
		r := entry.release
		if isMeasured(r) || premeasureTier(r, false) != 0 || tried[normalizeReleaseTitle(r.Title)] || isPackEntry(entry) || fightPart(r.Title) > 1 || u.onMount(t, entry, true) {
			continue
		}
		rank, ok := exploreRank(r)
		if !ok {
			continue
		}
		id, usable := u.measurableCopy(t, r, true)
		if !usable {
			continue
		}
		key := [3]int{rank[0], rank[1], position}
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
