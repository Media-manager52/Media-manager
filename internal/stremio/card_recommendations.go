package stremio

// recommendedMinResolution keeps the Danish-first pick from choosing a
// low-quality copy: Danish evidence only outranks resolution among files of
// at least 720p (qualityOrder resolution 3), unless there are none.
const recommendedMinResolution = 3

// recommendedKind is the best eligible file: highest Danish speech/subtitle
// evidence first, then highest resolution, then the existing list order.
// Complete series packs and a fight night's prelims only count when nothing
// else is there, and neither does a foreign dub or a 3D copy.
//
// In a series list a season pack wins at equal Danish evidence (score and
// subtitle evidence).
func recommendedKind(entries []streamEntry, series bool) int {
	hasGood := false
	for _, entry := range entries {
		if entry.release.lastResort == lastResortNone && !entry.completeSeries && fightPart(entry.release.Title) == 0 && qualityOrder(entry.release).resolution >= recommendedMinResolution {
			hasGood = true
			break
		}
	}
	eligible := func(e streamEntry) bool {
		return e.release.lastResort == lastResortNone && !e.completeSeries && fightPart(e.release.Title) == 0 && (!hasGood || qualityOrder(e.release).resolution >= recommendedMinResolution)
	}
	pick, pickScore, pickSub, pickRes, pickPack := -1, -1, 0, -1, false
	for i, entry := range entries {
		if !eligible(entry) {
			continue
		}
		score := danishScore(entry.release)
		res := qualityOrder(entry.release).resolution
		sub, pack := 0, false
		if series {
			sub, pack = subtitleEvidenceRank(entry.release.subtitleLabel()), preferredPack(entry)
		}
		// Danish evidence first; in a series list then a season pack (one
		// grab covers the season); then resolution; then a file every TV
		// shows right beats Dolby Vision without an HDR10 fallback.
		better := pick < 0 || score > pickScore || score == pickScore && sub > pickSub ||
			score == pickScore && sub == pickSub && pack && !pickPack ||
			score == pickScore && sub == pickSub && pack == pickPack && (res > pickRes ||
				res == pickRes && needsDolbyVision(entries[pick].release) && !needsDolbyVision(entry.release))
		if better {
			pick, pickScore, pickSub, pickRes, pickPack = i, score, sub, res, pack
		}
	}
	if pick < 0 {
		return 0
	}
	return pick
}

// smallerCopy finds the smallest WEB or Blu-ray 1080p file that is clearly
// lighter than the recommended one. It prefers a copy with the same Danish
// evidence as the recommended file, and when the recommended file is 4K it
// falls back to the best lighter 1080p copy so devices that cannot play 4K
// still get a playable option.
func smallerCopy(entries []streamEntry, taken map[int]cardRole, pick int, kind string) (int, bool) {
	rec := entries[pick]
	recIs4K := qualityOrder(rec.release).resolution >= 6
	// A season pack's size is the whole season's: no single file compares.
	if rec.size <= 0 || isSeasonPackEntry(rec) || (!recIs4K && len(entries) < 4) || len(entries) < 2 {
		return 0, false
	}
	floor := int64(2 << 30)
	if kind == "series" {
		floor = 400 << 20
	}
	want := danishScore(rec.release)
	pickWithMinDanish := func(minDanish int) (int, bool) {
		found, bestScore, bestSize := -1, -1, int64(0)
		for i, entry := range entries {
			if _, ok := taken[i]; ok || entry.release.lastResort != lastResortNone || entry.completeSeries || isSeasonPackEntry(entry) || entry.size < floor || float64(entry.size) > smallerShare*float64(rec.size) {
				continue
			}
			q := qualityOrder(entry.release)
			score := danishScore(entry.release)
			if q.resolution != 4 || q.source < 3 || score < minDanish || fightPart(entry.release.Title) != 0 || needsDolbyVision(entry.release) {
				continue
			}
			if found < 0 || score > bestScore || score == bestScore && entry.size < bestSize {
				found, bestScore, bestSize = i, score, entry.size
			}
		}
		return found, found >= 0
	}
	if idx, ok := pickWithMinDanish(want); ok {
		return idx, true
	}
	if recIs4K && want > 0 {
		return pickWithMinDanish(0)
	}
	return 0, false
}
