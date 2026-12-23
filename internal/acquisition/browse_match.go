package acquisition

import (
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/releases"
)

func browseMatches(o releases.Observation, media catalog.MediaItem, in BrowseInput) bool {
	if card, ok := parseBoxingCard(in); ok {
		return card.matches(o.Title) && !sportsExtra(o.Title)
	}
	if match, ok := sportsEpisodeMatches(o, media, in); ok {
		return match
	}
	if date, ok := in.eventDate(); ok && in.Kind == catalog.KindMovie && sportsDateConflicts(o.Title, date) {
		return false
	}
	if card, ok := parseFightCard(media.Title); ok && in.Kind == catalog.KindMovie {
		// UFC uploads carry the card number or the fighters, rarely the year
		// and never the IMDb title, so the normal title/year check cannot apply.
		return card.matches(o.Title) && !sportsExtra(o.Title) && !conflictingIMDb(o, in)
	}
	verdict := constrainMediaMatch(o, releases.Evaluation{Verdict: releases.VerdictEligible}, media)
	if verdict.Verdict != releases.VerdictEligible {
		return false
	}
	if in.Kind == catalog.KindMovie {
		return !sportsEventTitle.MatchString(strings.TrimSpace(media.Title)) || !sportsExtra(o.Title)
	}
	// A name that states its episodes (S09E01E02, S10E17-E18, S01E01-13) is
	// matched on them; providers give such an upload one arbitrary number.
	span, spanned := releases.ParseEpisodeSpan(o.Title)
	if spanned && (span.Season != int(in.Season) || !span.Playable(int(in.Episode))) {
		return false
	}
	season, episode, pack := false, spanned, false
	for _, f := range o.Facts {
		if f.Name == "release_scope" && (f.State == releases.FactObserved || f.State == releases.FactInferred) {
			for _, v := range f.Values {
				if v == "season_pack" {
					pack = true
				}
			}
		}
	}
	for _, f := range o.Facts {
		if f.State != releases.FactObserved && f.State != releases.FactInferred {
			if f.Name == "season_number" || (f.Name == "episode_number" || f.Name == "episode") && !spanned {
				return false
			}
			continue
		}
		switch f.Name {
		case "season_number":
			for _, v := range f.Values {
				if v != strconv.Itoa(int(in.Season)) {
					return false
				}
				season = true
			}
		case "episode_number", "episode":
			if spanned {
				continue
			}
			for _, v := range f.Values {
				n, err := strconv.Atoi(strings.TrimPrefix(strings.ToLower(v), "e"))
				if err == nil && n == 0 && pack {
					continue
				}
				if err != nil || n != int(in.Episode) {
					return false
				}
				episode = true
			}
		case "release_scope":
			for _, v := range f.Values {
				if v == "season_pack" {
					pack = true
				}
			}
		}
	}
	return season && (episode || pack)
}
func browseRank(facts []releases.Fact) int {
	rank := 0
	for _, f := range facts {
		if f.State != releases.FactObserved && f.State != releases.FactInferred {
			continue
		}
		for _, v := range f.Values {
			if f.Name == "subtitle_languages" && v == "da" {
				if f.State == releases.FactObserved {
					rank += 100000
				} else {
					rank += 50000
				}
			}
			if f.Name == "resolution" {
				switch v {
				case "2160p":
					rank += 400
				case "1080p":
					rank += 300
				case "720p":
					rank += 200
				}
			}
		}
	}
	return rank
}

// browseTiming is one provider's share of a stream-list search: from the
// start of the search until its results were in, including any wait for a
// worker, an in-flight slot or a pacing interval.
type browseTiming struct {
	name    string
	state   string
	elapsed time.Duration
}

// logBrowseTimings records how long a fresh (uncached) stream-list search took
// and which providers it waited for, slowest first. It holds indexer names,
// states and durations only.
func logBrowseTimings(in BrowseInput, total time.Duration, timings []browseTiming) {
	sort.Slice(timings, func(a, b int) bool { return timings[a].elapsed > timings[b].elapsed })
	parts := make([]string, 0, len(timings))
	for _, timing := range timings {
		parts = append(parts, fmt.Sprintf("%s=%dms/%s", timing.name, timing.elapsed.Milliseconds(), timing.state))
	}
	slog.Info("stream search", "kind", string(in.Kind), "elapsed_ms", total.Milliseconds(), "providers", strings.Join(parts, ", "))
}

// conflictingIMDb reports an upload the indexer tied to another IMDb title.
func conflictingIMDb(o releases.Observation, in BrowseInput) bool {
	for _, f := range o.Facts {
		if f.Name == "imdb_id" && f.State == releases.FactObserved && in.IMDb != "" {
			for _, v := range f.Values {
				if !providerIdentityEqual("imdb_id", v, in.IMDb) {
					return true
				}
			}
		}
	}
	return false
}
