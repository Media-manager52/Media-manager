package stremio

import (
	"fmt"
	"math"
	"regexp"
)

// Card limits per resolution, after the highlighted cards. The list is kept
// short for the family (▶ Afspil and a few alternatives, maxUsenetStreams in
// all); a 4K-heavy list still offers 1080p files, and files that would look
// the same on screen are shown once. Every other release stays registered as
// an automatic fallback behind the shown cards (rememberRanks).
const (
	max4KCards    = 4
	max1080pCards = 4
	maxOtherCards = 2
	maxLookAlikes = 1
)

func trimCards(streams []map[string]any, entries []streamEntry, roles []cardRole, limit int) []map[string]any {
	out := []map[string]any{}
	perTier := map[int]int{}
	looks := map[string]int{}
	// A fight night's prelims and early prelims are separate broadcasts: the
	// first card of each part is always kept, even past the limit.
	parts := map[int]bool{}
	for i, stream := range streams {
		part := fightPart(entries[i].release.Title)
		first := !parts[part]
		if len(out) >= limit {
			if first {
				parts[part] = true
				out = append(out, stream)
			}
			continue
		}
		look := fmt.Sprint(stream["name"], "|", sizeSuffix.ReplaceAllString(fmt.Sprint(stream["title"]), ""))
		if roles[i] != cardPlain {
			looks[look]++
			parts[part] = true
			out = append(out, stream)
			continue
		}
		tier, cap := 0, maxOtherCards
		switch qualityOrder(entries[i].release).resolution {
		case 6:
			tier, cap = 6, max4KCards
		case 4:
			tier, cap = 4, max1080pCards
		case 3:
			tier = 3 // 1440p files cannot exhaust the 720p alternatives.
		}
		if !first && (perTier[tier] >= cap || looks[look] >= maxLookAlikes) {
			continue
		}
		perTier[tier]++
		looks[look]++
		parts[part] = true
		out = append(out, stream)
	}
	return out
}

// sizeSuffix is the file size at the end of a card's text; two cards that
// differ only in it look alike.
var sizeSuffix = regexp.MustCompile(` · [0-9]+(,[0-9])? (MB|GB)$`)

// sameFileShare: two uploads of the same resolution whose sizes differ by at
// most this share are the same file posted twice ("-Aisha" and
// "-Aisha@RFX", or a name without the group). Only the indexer's NZB
// overhead differs.
const sameFileShare = 0.001

// mergeSameFiles keeps one card per file when the names differ. The kept
// card is a prepared one, else the one with the best Danish evidence.
func mergeSameFiles(entries []streamEntry) []streamEntry {
	out := make([]streamEntry, 0, len(entries))
	for _, entry := range entries {
		dup := -1
		for i, kept := range out {
			if entry.size > 0 && kept.size > 0 && qualityFromFacts(entry.release) == qualityFromFacts(kept.release) &&
				entry.completeSeries == kept.completeSeries && sameSpeech(entry, kept) &&
				math.Abs(float64(entry.size-kept.size)) <= sameFileShare*float64(max(entry.size, kept.size)) {
				dup = i
				break
			}
		}
		if dup < 0 {
			out = append(out, entry)
			continue
		}
		kept := out[dup]
		measured, keptMeasured := isMeasured(entry.release), isMeasured(kept.release)
		better := entry.ready && !kept.ready ||
			entry.ready == kept.ready && (measured && !keptMeasured ||
				measured == keptMeasured && danishScore(entry.release) > danishScore(kept.release))
		if better {
			out[dup] = entry
		}
	}
	return out
}

// wholeSeriesTag marks a whole-series collection named without a season
// range (Show.Complete.Series).
var wholeSeriesTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])complete[.\s_-]+series(?:[.\s_-]|$)`)

// seasonListTag is several seasons in other words than S01-S05: Season.1-5,
// Seasons.1.to.5, S01.to.S05 or S01.S02.S03.
var seasonListTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:` +
	`seasons?[.\s_-]*[0-9]{1,2}(?:-|[.\s_]*(?:&|\+|,|to[.\s_]|and[.\s_]|-[.\s_]*season)[.\s_-]*(?:season[.\s_-]*)?)[0-9]{1,2}|` +
	`seasons[.\s_-]*[0-9]{1,2}[.\s_]*-[.\s_]*[0-9]{1,2}|` +
	`S[0-9]{1,2}(?:[.\s_&+,-]+(?:(?:to|and)[.\s_]+)?S[0-9]{1,2})+)(?:[.\s_-]|$)`)

// coversSeveralSeasons recognises a whole-series pack: one with a season range
// or list, or "Complete Series" without a single season in the name.
func coversSeveralSeasons(title string) bool {
	return multiSeasonTag.MatchString(title) || seasonListTag.MatchString(title) ||
		wholeSeriesTag.MatchString(title) && !seasonPackTag.MatchString(title) && !namedSeasonTag.MatchString(title)
}

// preferredPack is a season pack of at least 720p that every TV shows right.
// One grab covers the whole season and every next episode is then already
// prepared, so it comes before single episodes of the same Danish evidence.
// Not a whole-series pack, never a part of the season (S04.Part.1) and never a
// few episodes (S01E01-E02), even when
// Media Manager guessed it to be a season pack.
func preferredPack(e streamEntry) bool {
	r := e.release
	scoped := r.value("release_scope") == "season_pack"
	if e.completeSeries || coversSeveralSeasons(r.Title) ||
		episodeRangeTag.MatchString(r.Title) || seasonPartTag.MatchString(r.Title) || seasonExtrasTag.MatchString(r.Title) || needsDolbyVision(r) {
		return false
	}
	return (scoped || isSeasonPack(r.Title)) && qualityOrder(r).resolution >= recommendedMinResolution
}
