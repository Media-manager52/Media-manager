package stremio

// releaseBingeGroup lets Nuvio pick the same kind of file for the next
// episode: library files and indexer releases share the resolution groups.
func releaseBingeGroup(r usenetRelease) string {
	return bingeGroup(qualityFromFacts(r))
}

func bingeGroup(quality string) string {
	if quality != "" {
		return "media-manager-" + quality
	}
	return ""
}

// danishScore: 2 for Danish speech or reported Danish subtitles, 1 for a
// Danish release tag, 0 otherwise.
func danishScore(r usenetRelease) int {
	if hasDanishAudio(r) {
		return 2
	}
	switch subtitleEvidenceRank(r.subtitleLabel()) {
	case 3:
		return 2
	case 2:
		return 1
	}
	return 0
}

const (
	maxReadyHighlights = 2
	// A "Mindre fil" is at most this share of the recommended file's size.
	smallerShare = 0.6
)

// highlight puts the best few files at the top of a quality-sorted list and
// says what each one is for:
//
//   - ▶ Afspil: prefers Danish speech or Danish subtitles, then the best
//     resolution.
//   - ⚡ Starter med det samme: up to two prepared files. With readyFirst
//     (PLAYBACK_READY_FIRST) they come before the recommended file.
//   - Mindre fil: the smallest 1080p copy, for a slow connection.
//
// The rest keep their order. Kids lists keep their own order (Danish speech
// first) and only get the names.
func highlight(entries []streamEntry, kids, readyFirst bool, kind string) ([]streamEntry, []cardRole) {
	roles := make([]cardRole, len(entries))
	if len(entries) == 0 {
		return entries, roles
	}
	if kids {
		roles[0] = cardRecommended
		for i := 1; i < len(entries); i++ {
			if entries[i].ready && entries[i].release.lastResort == lastResortNone {
				roles[i] = cardReady
			}
		}
		return entries, roles
	}
	pick := recommendedKind(entries, kind == "series")
	taken := map[int]cardRole{pick: cardRecommended}
	ready := []int{}
	for i, entry := range entries {
		if len(ready) == maxReadyHighlights {
			break
		}
		if i != pick && entry.ready && entry.release.lastResort == lastResortNone {
			taken[i] = cardReady
			ready = append(ready, i)
		}
	}
	order := append([]int{pick}, ready...)
	if readyFirst {
		order = append(ready, pick)
	}
	if small, ok := smallerCopy(entries, taken, pick, kind); ok {
		taken[small] = cardSmaller
		order = append(order, small)
	}
	out := make([]streamEntry, 0, len(entries))
	outRoles := make([]cardRole, 0, len(entries))
	for _, i := range order {
		out = append(out, entries[i])
		outRoles = append(outRoles, taken[i])
	}
	for i, entry := range entries {
		if _, ok := taken[i]; !ok {
			out = append(out, entry)
			outRoles = append(outRoles, cardPlain)
		}
	}
	return out, outRoles
}

// entryLessKind orders search results: in kids mode Danish speech leads; next
// come ready copies (when readyFirst is set), single episodes/season packs
// before complete-series packs, main fight cards before prelims, then by
// resolution. Within the same resolution, releases with Danish speech or
// subtitle evidence come before releases without (and releases observed
// without Danish rank below unknown), ahead of source/REMUX and other quality
// tiers.
//
// In a series list Danish
// evidence comes before the season pack and the pack before resolution: a
// pack covers the season with one grab, but never at the cost of Danish
// subtitles (adults) or speech (kids, already first).
func entryLessKind(a, b streamEntry, kids, readyFirst, series bool) bool {
	if kids {
		if da, db := measuredDanishAudio(a.release), measuredDanishAudio(b.release); da != db {
			return da
		}
		da, db := hasDanishAudio(a.release), hasDanishAudio(b.release)
		if da != db {
			return da
		}
	}
	// A foreign dub, then a 3D copy, only when nothing else is there; not even
	// a prepared one comes before a copy the viewer can follow.
	if a.release.lastResort != b.release.lastResort {
		return a.release.lastResort < b.release.lastResort
	}
	if readyFirst && a.ready != b.ready {
		return a.ready
	}
	// A complete-series collection is valid, but an episode stream should
	// prefer a season pack or single episode. Keep complete collections
	// available at the bottom so they can still be tried.
	if a.completeSeries != b.completeSeries {
		return !a.completeSeries
	}
	// A fight night's main card before its prelims and early prelims.
	if pa, pb := fightPart(a.release.Title), fightPart(b.release.Title); pa != pb {
		return pa < pb
	}
	if kids && a.speechRank != b.speechRank {
		return a.speechRank > b.speechRank
	}
	if series {
		if da, db := danishScore(a.release), danishScore(b.release); da != db {
			return da > db
		}
		if ra, rb := subtitleEvidenceRank(a.release.subtitleLabel()), subtitleEvidenceRank(b.release.subtitleLabel()); ra != rb {
			return ra > rb
		}
		// A season pack before single episodes: one grab covers the season.
		if pa, pb := preferredPack(a), preferredPack(b); pa != pb {
			return pa
		}
		// The episode itself before a file of two or more episodes.
		if ma, mb := severalEpisodes(a.release.Title), severalEpisodes(b.release.Title); ma != mb {
			return mb
		}
	}
	qa, qb := qualityOrder(a.release), qualityOrder(b.release)
	if qa.resolution != qb.resolution {
		return qa.resolution > qb.resolution
	}
	// Within the same resolution, Danish speech or subtitle evidence comes
	// ahead of source/REMUX, and releases observed without Danish rank below
	// unknown.
	if da, db := danishScore(a.release), danishScore(b.release); da != db {
		return da > db
	}
	ra := subtitleEvidenceRank(a.release.subtitleLabel())
	rb := subtitleEvidenceRank(b.release.subtitleLabel())
	if (ra < 0) != (rb < 0) {
		return ra >= 0
	}
	// A file every TV shows correctly before Dolby Vision without an
	// HDR10 fallback, which only Dolby Vision players show right.
	if na, nb := needsDolbyVision(a.release), needsDolbyVision(b.release); na != nb {
		return nb
	}
	// Quality next: source, HDR and audio. Exact bitrate/size ties are
	// decided later so measured group reliability can break them.
	if cmp := compareQualityCore(qa, qb); cmp != 0 {
		return cmp > 0
	}
	// A release group with a reliable measured record across titles wins a
	// tie, and a group with many unreadable uploads is demoted below neutral
	// groups. Hard language, device and quality rules above are unchanged.
	if a.groupRank != b.groupRank {
		return a.groupRank > b.groupRank
	}
	if cmp := compareQuality(qa, qb); cmp != 0 {
		return cmp > 0
	}
	// For equal quality, prefer a prepared/verified copy, then subtitle
	// evidence, then the larger file.
	if a.ready != b.ready {
		return a.ready
	}
	if a.verified != b.verified {
		return a.verified
	}
	if ra != rb {
		return ra > rb
	}
	return a.size > b.size
}
