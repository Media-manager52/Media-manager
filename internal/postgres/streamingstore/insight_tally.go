package streamingstore

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var reliabilityTitleMetadata = regexp.MustCompile(`^(?:(?:19|20)[0-9]{2}|nordic|danish|multi|dk|dkdub|s[0-9]{1,3}(?:e[0-9]{1,4})?|e[0-9]{1,4}|2160p|1080p|720p|480p|4k|uhd|hdr|hdr10|web|webdl|webrip|web-?dl|bluray|blu-?ray|bdrip|brrip|hdrip|remux|hdtv|dvdrip)$`)

// reliabilityTitleKey groups releases of the same title across resolutions,
// language tags and episode markers, so one film copied many times cannot
// satisfy the cross-title requirement.
func reliabilityTitleKey(title string) string {
	tokens := strings.FieldsFunc(title, func(r rune) bool {
		return r == '.' || r == ' ' || r == '_' || r == '-'
	})
	var key strings.Builder
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if key.Len() > 0 && reliabilityTitleMetadata.MatchString(lower) {
			break
		}
		for _, r := range lower {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				key.WriteRune(r)
			}
		}
	}
	return key.String()
}

type reliabilityTally struct {
	measured, unreadable int
	titles               map[string]struct{}
	uploads              map[string]string
}

func addReliabilityMeasurement(tallies map[string]*reliabilityTally, title, outcome, hash, part string) {
	group := releaseGroupName(title)
	if group == "" {
		return
	}
	tally := tallies[group]
	if tally == nil {
		tally = &reliabilityTally{titles: map[string]struct{}{}, uploads: map[string]string{}}
		tallies[group] = tally
	}
	if key := reliabilityTitleKey(title); key != "" {
		tally.titles[key] = struct{}{}
	}
	key := hash + "|" + part
	if hash == "" {
		key = title + "|" + part
	}
	if previous, duplicate := tally.uploads[key]; duplicate {
		// Same upload seen through two indexers: unreadable wins regardless of
		// scan order, so duplicate rows can never hide a bad copy.
		if previous == "unreadable" || outcome != "unreadable" {
			return
		}
		tally.measured--
		tally.unreadable++
		tally.uploads[key] = "unreadable"
		return
	}
	tally.uploads[key] = outcome
	if outcome == "unreadable" {
		tally.unreadable++
	} else {
		tally.measured++
	}
}

func finalizeReliabilityGroups(tallies map[string]*reliabilityTally) []ReleaseGroupReliability {
	all := make([]ReleaseGroupReliability, 0, len(tallies))
	for name, tally := range tallies {
		if tally.measured+tally.unreadable < reliabilityGroupMinAttempts {
			continue
		}
		all = append(all, ReleaseGroupReliability{
			Name: name, Measured: tally.measured, Unreadable: tally.unreadable,
			Rank: reliabilityRank(tally.measured, tally.unreadable, len(tally.titles)),
		})
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Rank != b.Rank {
			return a.Rank > b.Rank
		}
		if a.Measured != b.Measured {
			return a.Measured > b.Measured
		}
		return a.Name < b.Name
	})
	// Keep every preferred and demoted group; only trim neutral filler on the
	// owner-facing list so a demotion can never be pushed out by neutral data.
	ranked := 0
	for _, group := range all {
		if group.Rank != 0 {
			ranked++
		}
	}
	keepNeutral := reliabilityGroupLimit - ranked
	if keepNeutral < 0 {
		keepNeutral = 0
	}
	out := make([]ReleaseGroupReliability, 0, min(reliabilityGroupLimit, len(all)))
	for _, group := range all {
		if group.Rank != 0 {
			out = append(out, group)
			continue
		}
		if keepNeutral > 0 {
			out = append(out, group)
			keepNeutral--
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Rank != b.Rank {
			return a.Rank > b.Rank
		}
		if a.Measured != b.Measured {
			return a.Measured > b.Measured
		}
		return a.Name < b.Name
	})
	return out
}
