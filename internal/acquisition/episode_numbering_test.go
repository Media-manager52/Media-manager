package acquisition

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func numberingSearch() postgres.SearchContext {
	year := uint16(2004)
	return postgres.SearchContext{Variant: "season:23:episode:02", Media: catalog.MediaItem{Kind: catalog.KindSeries, Title: "Operation X", Year: &year, Identities: []catalog.ExternalIdentity{{Namespace: "imdb", Value: "tt0451553", State: catalog.IdentityVerified}}}, EpisodeNumbering: packs.AnnualEpisodeNumbering(23, []packs.ExpectedEpisode{{Key: packs.EpisodeKey{Season: 23, Episode: 1}, AirDate: "2026-04-15"}, {Key: packs.EpisodeKey{Season: 23, Episode: 2}, AirDate: "2026-06-10"}})}
}
func TestAnnualSearchAlternatesWithoutAdditionalProviderCalls(t *testing.T) {
	s := numberingSearch()
	req := newznab.SearchRequest{Mode: "tvsearch", Limit: 100, Extended: true, Categories: []int{5000}, Params: []newznab.Param{{Name: "q", Value: "Operation X"}, {Name: "imdbid", Value: "0451553"}, {Name: "season", Value: "23"}, {Name: "ep", Value: "2"}}}
	if got := numberedSearchRequest(s, req, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)); len(got.Params) != 4 {
		t.Fatal("primary changed")
	}
	s.CompleteSearches = 1
	got := numberedSearchRequest(s, req, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC))
	if len(got.Params) != 1 || got.Params[0].Name != "imdbid" || got.Limit != 100 || !got.Extended || got.Categories[0] != 5000 {
		t.Fatalf("alternate=%+v", got)
	}
	s.CompleteSearches = 2
	if got = numberedSearchRequest(s, req, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)); len(got.Params) != 4 {
		t.Fatal("primary did not rotate back")
	}
	s.CompleteSearches = 1
	req.Params = []newznab.Param{{Name: "q", Value: "Operation X"}, {Name: "season", Value: "23"}}
	if got = numberedSearchRequest(s, req, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)); len(got.Params) != 2 {
		t.Fatal("unidentified broad query enabled")
	}
}
func TestAnnualSearchAsksForAirDateOnOldTargets(t *testing.T) {
	s := numberingSearch()
	s.Variant = "season:33:episode:29"
	s.Media.Title = "WWE Monday Night Raw"
	s.Media.Metadata = &catalog.MediaMetadata{Aliases: []catalog.MetadataAlias{{Name: "WWE Raw", Source: "tmdb"}, {Name: "レッスルマニア", Source: "tmdb"}}}
	s.EpisodeNumbering = packs.AnnualEpisodeNumbering(33, []packs.ExpectedEpisode{{Key: packs.EpisodeKey{Season: 33, Episode: 29}, AirDate: "2025-07-21"}, {Key: packs.EpisodeKey{Season: 33, Episode: 30}, AirDate: "2025-07-28"}})
	req := newznab.SearchRequest{Mode: "tvsearch", Limit: 100, Extended: true, Categories: []int{5000}, Params: []newznab.Param{{Name: "q", Value: "WWE Monday Night Raw"}, {Name: "tvdbid", Value: "76779"}, {Name: "season", Value: "33"}, {Name: "ep", Value: "29"}}}
	now := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)

	// First: the provider's daily-episode search, by series ID and air date.
	got := numberedSearchRequest(s, req, now)
	if len(got.Params) != 3 || got.Params[0] != (newznab.Param{Name: "tvdbid", Value: "76779"}) || got.Params[1] != (newznab.Param{Name: "season", Value: "2025"}) || got.Params[2] != (newznab.Param{Name: "ep", Value: "07/21"}) {
		t.Fatalf("daily episode search=%+v", got.Params)
	}
	if got.Mode != "tvsearch" || got.Limit != 100 || !got.Extended || got.Categories[0] != 5000 {
		t.Fatalf("request shape changed: %+v", got)
	}
	if _, shared := seasonRequest(got, "WWE Raw"); shared {
		t.Fatal("a daily episode search was widened to a whole year")
	}

	// Next: the air date by text under the shortest name.
	s.CompleteSearches = 1
	got = numberedSearchRequest(s, req, now)
	if len(got.Params) != 1 || got.Params[0].Name != "q" || got.Params[0].Value != "WWE Raw 2025 07 21" {
		t.Fatalf("old episode text search=%+v", got.Params)
	}

	// Then the scoped catalogue search, unchanged.
	s.CompleteSearches = 2
	if got = numberedSearchRequest(s, req, now); len(got.Params) != 4 {
		t.Fatalf("scoped search changed: %+v", got.Params)
	}
	s.CompleteSearches = 3
	if got = numberedSearchRequest(s, req, now); len(got.Params) != 3 || got.Params[2].Value != "07/21" {
		t.Fatalf("rotation did not return to the daily search: %+v", got.Params)
	}

	for _, variant := range []string{"season:33"} {
		s.Variant = variant
		for _, phase := range []uint64{0, 1} {
			s.CompleteSearches = phase
			if got = numberedSearchRequest(s, req, now); len(got.Params) != 4 {
				t.Fatalf("a whole season has no single date (phase %d): %+v", phase, got.Params)
			}
		}
	}
	s.Variant = "season:33:episode:29"
	noText := newznab.SearchRequest{Mode: "tvsearch", Params: []newznab.Param{{Name: "tvdbid", Value: "76779"}, {Name: "season", Value: "33"}}}
	for _, phase := range []uint64{0, 1} {
		s.CompleteSearches = phase
		if got = numberedSearchRequest(s, noText, now); len(got.Params) != 2 {
			t.Fatalf("indexer without text or episode search changed (phase %d): %+v", phase, got.Params)
		}
	}
	textOnly := newznab.SearchRequest{Mode: "tvsearch", Params: []newznab.Param{{Name: "q", Value: "WWE Monday Night Raw"}, {Name: "season", Value: "33"}, {Name: "ep", Value: "29"}}}
	s.CompleteSearches = 0
	if got = numberedSearchRequest(s, textOnly, now); len(got.Params) != 3 || got.Params[2].Value != "29" {
		t.Fatalf("a daily search without a series ID: %+v", got.Params)
	}
}

func TestShortSearchTitleRotatesAmongTheShortestLatinNames(t *testing.T) {
	s := numberingSearch()
	s.Media.Title = "WWE Friday Night SmackDown"
	s.Media.Metadata = &catalog.MediaMetadata{Aliases: []catalog.MetadataAlias{{Name: "WWE SmackDown", Source: "tmdb"}, {Name: "SmackDown Live", Source: "tmdb"}, {Name: "スマックダウン", Source: "tmdb"}}}
	if got := shortSearchTitle(s, 0); got != "WWE SmackDown" {
		t.Fatalf("phase 0=%q", got)
	}
	if got := shortSearchTitle(s, 1); got != "SmackDown Live" {
		t.Fatalf("phase 1=%q", got)
	}
	s.Media.Metadata = nil
	if got := shortSearchTitle(s, 5); got != "WWE Friday Night SmackDown" {
		t.Fatalf("only name=%q", got)
	}
}

func TestAnnualReleaseMappingRequiresIdentityAndFrozenScope(t *testing.T) {
	s := numberingSearch()
	now := time.Now().UTC()
	for _, c := range []struct {
		title, id string
		eligible  bool
	}{
		{"Operation.X.S2026E02.DANiSH.1080p.WEB.mkv", "0451553", true},
		{"Operation.X.2026.06.10.Flaaet.Af.Skat.DANiSH.1080p.WEB.mkv", "0451553", true},
		{"Operation.X.S2025E02.DANiSH.mkv", "0451553", false},
		{"Operation.X.S2026E02.DANiSH.mkv", "", true},
		{"Operation.X.2026.06.10.Flaaet.Af.Skat.DANiSH.1080p.WEB.mkv", "", true},
		{"Operation.X.S2026E02.1080p.WEB.mkv", "", false},
		{"Operation.X.Special.S2026E02.DANiSH.mkv", "", false},
		{"Operation.X.S2026E02.DANiSH.mkv", "9999999", false},
		{"Other.Show.S2026E02.DANiSH.mkv", "0451553", false},
	} {
		t.Run(c.title+"/"+c.id, func(t *testing.T) {
			o := releases.Observation{Title: c.title, Facts: []releases.Fact{{Name: "season_number", Values: []string{"20"}, State: releases.FactObserved}, {Name: "episode", Values: []string{"E00"}, State: releases.FactObserved}}}
			if c.id != "" {
				o.Facts = append(o.Facts, releases.Fact{Name: "imdb_id", Values: []string{c.id}, State: releases.FactObserved})
			}
			o = applyEpisodeNumbering(releases.InferTitleFacts(o, now), s, now)
			rules, _ := workflowScopeRules(s.Variant)
			evaluation, err := releases.Evaluate(o, rules)
			if err != nil {
				t.Fatal(err)
			}
			if (evaluation.Verdict == releases.VerdictEligible) != c.eligible {
				t.Fatalf("evaluation=%+v facts=%+v", evaluation, o.Facts)
			}
			original := false
			for _, f := range o.Facts {
				if f.Name == "unmapped_season_number" && f.Values[0] == "20" {
					original = true
				}
			}
			if !original {
				t.Fatal("original provider season evidence discarded")
			}
		})
	}
}

func TestAnnualPackMapsOnlyToCompleteSeasonWorkflow(t *testing.T) {
	s := numberingSearch()
	o := releases.Observation{Title: "Operation.X.S2026.DANiSH.1080p.WEB-DL", Facts: []releases.Fact{{Name: "imdb_id", Values: []string{"0451553"}, State: releases.FactObserved}, {Name: "season_number", Values: []string{"S2026"}, State: releases.FactObserved}}}
	o = applyEpisodeNumbering(releases.InferTitleFacts(o, time.Now().UTC()), s, time.Now().UTC())
	rules, _ := workflowScopeRules("season:23")
	e, err := releases.Evaluate(o, rules)
	if err != nil || e.Verdict != releases.VerdictEligible {
		t.Fatalf("annual pack blocked: %+v %v", e, err)
	}
	rules, _ = workflowScopeRules(s.Variant)
	e, err = releases.Evaluate(o, rules)
	if err != nil || e.Verdict != releases.VerdictRejected {
		t.Fatalf("episode workflow accepted whole pack: %+v %v", e, err)
	}
}

func TestProviderAirDateMapsOnlyAgainstFrozenSeasonNumbering(t *testing.T) {
	s := numberingSearch()
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	mapped := releases.Observation{
		Title: "Operation.X.Flaaet.Af.Skat.1080p.WEB",
		Facts: []releases.Fact{
			{Name: "imdb_id", Values: []string{"0451553"}, State: releases.FactObserved},
			{Name: "tv_air_date", Values: []string{"2026-06-10"}, State: releases.FactObserved},
		},
		ObservedAt: now,
	}
	mapped = applyEpisodeNumbering(releases.InferTitleFacts(mapped, now), s, now)
	rules, _ := workflowScopeRules(s.Variant)
	evaluation, err := releases.Evaluate(mapped, rules)
	if err != nil || evaluation.Verdict != releases.VerdictEligible || factValues(mapped.Facts, "episode_number")[0] != "2" {
		t.Fatalf("mapped evaluation=%+v facts=%+v err=%v", evaluation, mapped.Facts, err)
	}
	unmapped := mapped
	unmapped.Title = "Operation.X.Flaaet.Af.Skat.1080p.WEB"
	unmapped.Facts = []releases.Fact{
		{Name: "imdb_id", Values: []string{"0451553"}, State: releases.FactObserved},
		{Name: "tv_air_date", Values: []string{"2026-06-11"}, State: releases.FactObserved},
	}
	unmapped = applyEpisodeNumbering(releases.InferTitleFacts(unmapped, now), s, now)
	evaluation, err = releases.Evaluate(unmapped, rules)
	if err != nil || evaluation.Verdict == releases.VerdictEligible {
		t.Fatalf("unknown air date must not map: %+v %v", evaluation, err)
	}
	conflicting := mapped
	conflicting.Facts = []releases.Fact{
		{Name: "imdb_id", Values: []string{"0451553"}, State: releases.FactObserved},
		{Name: "tv_air_date", Values: []string{"2026-06-09", "2026-06-10"}, State: releases.FactConflicting},
	}
	conflicting = applyEpisodeNumbering(releases.InferTitleFacts(conflicting, now), s, now)
	if got := factValues(conflicting.Facts, "episode_number"); len(got) != 0 {
		t.Fatalf("conflicting air date mapped to %v", got)
	}
}
