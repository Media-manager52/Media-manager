package stremio

import (
	"time"
)

// isPackEntry is a whole-series pack: never prepared to be measured
// (AltMount would register every season). A season pack is measured from
// one episode, whose languages are every episode's (upload rules).
func isPackEntry(entry streamEntry) bool {
	return multiSeasonTag.MatchString(entry.release.Title)
}

func isSeasonPackEntry(entry streamEntry) bool {
	return entry.release.value("release_scope") == "season_pack" || isSeasonPack(entry.release.Title)
}

// premeasureCandidate is an upload to prepare: id is the copy prepared
// (never a treasure-maps copy), again marks a measured Danish upload that is
// no longer ready, remeasure a ready upload that was never measured.
type premeasureCandidate struct {
	comparison *selectionComparison
	entry      streamEntry
	id         string
	again      bool
	remeasure  bool
}

// backgroundSearch marks a search made by pre-measuring (rememberChoice).
type backgroundSearch struct{}

// pickPremeasureCandidate is the next upload to prepare: a measured Danish
// upload that is no longer ready, else the most promising unmeasured upload
// that is not ready (preparing a ready upload again would not measure it).
// tried holds the normalized names already tried.
func (u *usenetService) pickPremeasureCandidate(t target, entries []streamEntry, tried map[string]bool, danishOriginal bool) (premeasureCandidate, bool) {
	return u.pickPremeasureCandidateReserve(t, entries, tried, danishOriginal, true)
}

// pickCandidate reports whether a candidate exists, with or without the
// viewers' reserve of grabs.
func (u *usenetService) pickCandidate(t target, entries []streamEntry, tried map[string]bool, danishOriginal, reserve bool) bool {
	_, ok := u.pickPremeasureCandidateReserve(t, entries, tried, danishOriginal, reserve)
	return ok
}

func (u *usenetService) pickPremeasureCandidateReserve(t target, entries []streamEntry, tried map[string]bool, danishOriginal, reserve bool) (premeasureCandidate, bool) {
	skipped := u.nightSkips(t)
	usable := func(entry streamEntry) (string, bool) {
		r := entry.release
		if releaseBannedFor(t, r.Title) || releaseFailedFor(t, r.Title) || tried[normalizeReleaseTitle(r.Title)] || isPackEntry(entry) || fightPart(r.Title) > 1 {
			return "", false
		}
		return u.measurableCopy(t, r, reserve)
	}
	// own is the card's own copy when it may be prepared.
	own := func(entry streamEntry) bool {
		r := entry.release
		return !releaseBannedFor(t, r.Title) && !releaseFailedFor(t, r.Title) && !tried[normalizeReleaseTitle(r.Title)] && !isPackEntry(entry) && fightPart(r.Title) <= 1 && !skipped[releaseHealthKey(r)] && u.ownCopyUsable(r, reserve)
	}
	for _, entry := range entries {
		// Only the measured copy itself: another indexer's copy of the
		// name is another upload and is measured on its own.
		if own(entry) && playableDanish(entry.release) && !u.onMount(t, entry, true) {
			return premeasureCandidate{entry: entry, id: entry.release.ID, again: true}, true
		}
	}
	var best, previous premeasureCandidate
	var oldKey [4]int
	var bestKey [6]int
	found := false
	for position, entry := range entries {
		if isMeasured(entry.release) || u.onMount(t, entry, true) {
			continue
		}
		tier := premeasureTier(entry.release, danishOriginal)
		if tier == 0 {
			continue
		}
		id, ok := usable(entry)
		if !ok {
			continue
		}
		// A season pack before single episodes (one grab covers the
		// season), then resolution.
		packRank := 1
		if preferredPack(entry) {
			packRank = 0
		}
		baseline := [4]int{-min(tier, 3), packRank, premeasureResolutionRank(entry.release), position}
		if !found || lessKey(baseline[:], oldKey[:]) {
			previous, oldKey = premeasureCandidate{entry: entry, id: id}, baseline
		}
		p := u.selectionForecast(t, entry.release, id, danishOriginal)
		cached := u.listedChoice(id).cached || (id == entry.release.ID && entry.release.Cached)
		key := [6]int{-p.priority(true), cacheOrder(cached), -tier, packRank, premeasureResolutionRank(entry.release), position}
		if !found || lessKey(key[:], bestKey[:]) {
			best, bestKey, found = premeasureCandidate{entry: entry, id: id}, key, true
		}
	}
	if found {
		return compareChoices(best, previous, false, nil), true
	}
	// Last: a promising upload that is ready but was never measured.
	for _, entry := range entries {
		if isMeasured(entry.release) || premeasureTier(entry.release, danishOriginal) == 0 || !u.onMount(t, entry, false) {
			continue
		}
		if own(entry) {
			return premeasureCandidate{entry: entry, id: entry.release.ID, remeasure: true}, true
		}
	}
	return best, false
}

// measurableCopy is the choice to prepare for a card: the copy of the same
// release whose indexer has the most grabs left, so an indexer with a small
// daily allowance is spared while another has plenty. A tie keeps the card's
// own copy. Another copy counts only when it was listed by the same search
// as the card (an older one may have expired) and its indexer is not
// switched off. Treasure-maps copies and (with reserve) copies of an indexer
// down to the viewers' reserve are never chosen, nor is a copy skipped after
// failing on earlier nights. Without budgets it is the
// card's own copy, else the newest copy from tonight's search.
func (u *usenetService) measurableCopy(t target, r usenetRelease, reserve bool) (string, bool) {
	type copyOf struct {
		id, indexer string
		cached      bool
		seen        time.Time
	}
	name := normalizeReleaseTitle(r.Title)
	skipped := u.nightSkips(t)
	var copies []copyOf
	u.mu.Lock()
	since := time.Now().Add(-choiceFreshFor)
	if own, ok := u.choices[r.ID]; ok && own.seenAt.Add(-sameSearchWindow).After(since) {
		since = own.seenAt.Add(-sameSearchWindow)
	}
	for id, info := range u.choices {
		if id != r.ID && !info.unreadable && !info.measured && info.target == t && normalizeReleaseTitle(info.title) == name && !skipMeasuring(info.indexer) &&
			!multiSeasonTag.MatchString(info.title) && releaseIDPattern.MatchString(id) && !u.blockedLocked(info.healthKey) && !skipped[info.healthKey] &&
			info.seenAt.After(since) {
			copies = append(copies, copyOf{id: id, cached: info.cached, indexer: info.indexer, seen: info.seenAt})
		}
	}
	u.mu.Unlock()
	bestCached := false
	best, bestSpare, bestSeen, bestOwn := "", 0, time.Time{}, false
	if !skipped[releaseHealthKey(r)] && u.ownCopyUsable(r, reserve) {
		bestCached = r.Cached
		best, bestSpare, bestOwn = r.ID, u.grabsSpare(r.Indexer), true
	}
	for _, c := range copies {
		if reserve && !c.cached && u.grabsReserved(c.indexer) || u.indexerOff(c.indexer) {
			continue
		}
		spare := u.grabsSpare(c.indexer)
		if best == "" || c.cached && !bestCached || c.cached == bestCached && (spare > bestSpare || spare == bestSpare && !bestOwn && c.seen.After(bestSeen)) {
			bestCached = c.cached
			best, bestSpare, bestSeen, bestOwn = c.id, spare, c.seen, false
		}
	}
	return best, best != ""
}

// sameSearchWindow is how much earlier than the card another copy may have
// been listed and still count as the same search.
const sameSearchWindow = 10 * time.Second

// ownCopyUsable reports that the card's own copy may be prepared.
func (u *usenetService) ownCopyUsable(r usenetRelease, reserve bool) bool {
	return releaseIDPattern.MatchString(r.ID) && !r.Unreadable && !skipMeasuring(r.Indexer) && !u.indexerOff(r.Indexer) && !(reserve && !r.Cached && u.grabsReserved(r.Indexer))
}

// readyUnmeasured counts promising uploads that are ready but were never
// measured (Media Manager could not read them).
func (u *usenetService) readyUnmeasured(t target, entries []streamEntry, danishOriginal bool) int {
	count := 0
	for _, entry := range entries {
		if !isMeasured(entry.release) && premeasureTier(entry.release, danishOriginal) > 0 && u.onMount(t, entry, false) {
			count++
		}
	}
	return count
}

func cacheOrder(cached bool) int {
	if cached {
		return 0
	}
	return 1
}

func (u *usenetService) selectionForecast(t target, r usenetRelease, id string, original bool) streamForecast {
	if info := u.listedChoice(id); info.forecast.Reason != "" {
		return info.forecast
	}
	return u.forecast(t, r, 0, original)
}
