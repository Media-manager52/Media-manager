package releases

import "testing"

func TestParseEpisodeSpan(t *testing.T) {
	for _, test := range []struct {
		title       string
		first, last int
		covered     []int
		missing     []int
	}{
		{"Show.S09E01E02.1080p", 1, 2, []int{1, 2}, []int{3}},
		{"Show.S10E17-E18.1080p", 17, 18, []int{17, 18}, []int{16, 19}},
		{"Show.S01E01-E08.1080p", 1, 8, []int{1, 5, 8}, []int{9}},
		{"Show.S02E01-08.1080p", 1, 8, []int{1, 8}, []int{9}},
		{"Show S1E6-10", 6, 10, []int{8}, []int{5}},
		{"Show.S03E35-S03E36.1080p", 35, 36, []int{35, 36}, nil},
		{"Show S22E12 - S22E15 H264", 12, 15, []int{13}, nil},
		{"Show.S02E32E33E34.720p", 32, 34, []int{32, 33, 34}, nil},
		{"Show.S01E01-02-03.4K", 1, 3, []int{3}, []int{4}},
		{"Show.S01E11+E12.Title", 11, 12, []int{11, 12}, nil},
		{"Show.S03E26.E27.720p", 26, 27, []int{26, 27}, nil},
		// Two cartoon halves that are not neighbours, in either order.
		{"Show.S02E65E105.1080p", 65, 105, []int{65, 105}, []int{66, 104}},
		{"Show.S03E25E23.HDTV", 23, 25, []int{23, 25}, []int{24}},
	} {
		span, ok := ParseEpisodeSpan(test.title)
		if !ok || span.First != test.first || span.Last != test.last {
			t.Errorf("%s: %+v %v, want %d-%d", test.title, span, ok, test.first, test.last)
			continue
		}
		for _, episode := range test.covered {
			if !span.Covers(episode) {
				t.Errorf("%s does not cover %d", test.title, episode)
			}
		}
		for _, episode := range test.missing {
			if span.Covers(episode) {
				t.Errorf("%s covers %d", test.title, episode)
			}
		}
	}
	for _, title := range []string{
		"Show.S01E05.1080p.WEB-DL", "Show.S01.1080p", "Show.S01E06E06.German",
		// Clock times, production numbers and titles that start with a number.
		"24.2001-S01E01-12-00.A.M", "Show.2025-S01E08-2-00.P.M", "Show.S01E12-08.18.Uhr",
		"show.s05e20.e603-GRP", "Show.S17E01-100.Years", "Show-S04E01-30.Days.Without",
		"Show S09E12 - 22 Uhr", "Show.S01E01-1080p", "Show-S01E14-014-Title",
	} {
		if span, ok := ParseEpisodeSpan(title); ok {
			t.Errorf("%s read as %+v", title, span)
		}
	}
}

func TestSpanPlayableNeedsANumberThePlayerCanFind(t *testing.T) {
	for _, test := range []struct {
		title   string
		episode int
		want    bool
	}{
		{"Show.S04E19-20.1080p", 19, true},
		{"Show.S04E19-20.1080p", 20, false}, // one file, named after the first
		{"Show.S04E19-E20.1080p", 20, true},
		{"Show.S04E01-10.1080p", 10, true}, // a pack of single files
	} {
		span, ok := ParseEpisodeSpan(test.title)
		if !ok || span.Playable(test.episode) != test.want {
			t.Errorf("%s episode %d: want %v", test.title, test.episode, test.want)
		}
	}
}

func TestSeasonExtrasAreNotEpisodes(t *testing.T) {
	for title, want := range map[string]bool{
		"Show.S02.EXTRAS.1080p.BluRay": true, "Show.S02.BONUS.MULTi": true,
		"Extras.S01.1080p": false, "Show.S02.1080p.BluRay": false, "Show.S02E03.Extras.1080p": false,
	} {
		if SeasonExtras(title) != want {
			t.Errorf("SeasonExtras(%s) != %v", title, want)
		}
	}
}

// A number that begins an episode's title does not end a range.
func TestEpisodeTitleNumberIsNoRange(t *testing.T) {
	for _, title := range []string{"Show-S04E04-30.Days.Without.1080p", "Show-S01E01-24.Hours.1080p", "Show-S01E05-12.Days.1080p"} {
		if span, ok := ParseEpisodeSpan(title); ok {
			t.Errorf("%s read as %d-%d", title, span.First, span.Last)
		}
	}
	for title, last := range map[string]int{
		"Show.S01E01-13.1080p": 13, "Show.S01E01-13.GERMAN.DL.720p": 13, "Show.S01E01-24": 24, "Show.S01E01-08.DRTV.1080p.WEB-DL": 8, "Show.S01E01-06.TV2PLAY.1080p": 6,
		"Show.S01E01-10.WEB-DL.1080p": 10, "Show.S05E05-06.Two.Stories.1080p": 6, "Show.S01E01-03 (2019)": 3,
	} {
		if span, ok := ParseEpisodeSpan(title); !ok || span.Last != last {
			t.Errorf("%s: %d %v", title, span.Last, ok)
		}
	}
	if !SeasonExtras("Show-S02.EXTRAS.1080p") {
		t.Error("extras after a dash")
	}
}
