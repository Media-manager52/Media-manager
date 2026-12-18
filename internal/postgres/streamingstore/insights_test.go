package streamingstore

import (
	"fmt"
	"testing"
)

func TestNameHintUsesPrecedenceOrder(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Film.2020.NORDiC.DANiSH.1080p": "NORDiC",
		"Film.2020.DANiSH.MULTi.1080p":  "DANiSH",
		"Film.2020.MULTi.1080p.DK.WEB":  "MULTi",
		"Film.2020.1080p.DK.WEB-DL":     "DK",
		"Film-2020-DK-1080p":            "DK",
		"Film.2020.Nordic.1080p":        "NORDiC",
		"Film.2020.danish.1080p":        "DANiSH",
		"Film.2020.Multilingual.1080p":  "none",
		"Film.2020.DKDUB.1080p":         "none",
		"Film.2020.1080p.WEB-DL":        "none",
	} {
		if got := nameHint(title); got != want {
			t.Errorf("nameHint(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestReleaseGroupNameIsAlphanumericAfterLastDash(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Film.2020.1080p.WEB-DL-NTb":    "ntb",
		"Film.2020.1080p.WEB-DL-NTb[1]": "ntb1",
		"Film-2020-Good Group!":         "goodgroup",
		"Film.2020.1080p.WEB-DL-":       "",
		"Film.2020.1080p.WEB.DL":        "",
	} {
		if got := releaseGroupName(title); got != want {
			t.Errorf("releaseGroupName(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestReliabilityRankUsesConservativeThresholds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		measured, unreadable, titles, want int
	}{
		{9, 0, 5, 0},
		{10, 0, 1, 0},
		{10, 0, 2, 1},
		{10, 1, 2, 1},
		{9, 1, 2, 1},
		{9, 2, 2, 0},
		{10, 2, 2, 0},
		{7, 3, 2, -1},
		{10, 4, 2, 0},
		{12, 6, 3, -1},
		{0, 10, 2, -1},
	} {
		if got := reliabilityRank(tc.measured, tc.unreadable, tc.titles); got != tc.want {
			t.Errorf("reliabilityRank(%d,%d,%d) = %d, want %d", tc.measured, tc.unreadable, tc.titles, got, tc.want)
		}
	}
}

func TestReliabilityRejectsFormatSuffixesAndDeduplicatesCopies(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"Film.2020.1080p.WEB-DL":     "",
		"Film.2020.1080p.Blu-Ray":    "",
		"Film.2020.1080p.WEB-DL-NTb": "ntb",
	} {
		if got := releaseGroupName(title); got != want {
			t.Errorf("releaseGroupName(%q) = %q, want %q", title, got, want)
		}
	}
	if got := reliabilityTitleKey("The.Matrix.1999.1080p.WEB-DL-NTb"); got != "thematrix1999" {
		t.Fatalf("title key = %q, want thematrix1999", got)
	}
	if got := reliabilityTitleKey("The.Matrix.1999.2160p.BluRay-NTb"); got != "thematrix1999" {
		t.Fatalf("title key for 2160p = %q, want thematrix1999", got)
	}

	tallies := map[string]*reliabilityTally{}
	// Ten copies of one upload and one title must not establish a rank.
	for i := 0; i < 10; i++ {
		addReliabilityMeasurement(tallies, "Film.2020.1080p.WEB-DL-Good", "measured", "samehash", "")
	}
	addReliabilityMeasurement(tallies, "Film.2020.1080p.WEB-DL-Good", "unreadable", "samehash", "")
	for i := 0; i < 9; i++ {
		addReliabilityMeasurement(tallies, "Film.2020.1080p.WEB-DL-Good", "measured", fmt.Sprintf("hash%d", i), "")
	}
	tally := tallies["good"]
	if tally == nil || tally.measured != 10 || tally.unreadable != 0 || len(tally.titles) != 1 {
		t.Fatalf("dedup tally = %+v", tally)
	}
	if got := finalizeReliabilityGroups(tallies); len(got) != 1 || got[0].Rank != 0 {
		t.Fatalf("one-title copies got rank: %+v", got)
	}
}

func TestFinalizeReliabilityGroupsKeepsRankedGroupsBeyondLimit(t *testing.T) {
	t.Parallel()
	tallies := map[string]*reliabilityTally{}
	for i := 0; i < reliabilityGroupLimit+5; i++ {
		name := fmt.Sprintf("neutral%02d", i)
		tallies[name] = &reliabilityTally{measured: 3, titles: map[string]struct{}{"a": {}, "b": {}}, uploads: map[string]struct{}{}}
	}
	tallies["bad"] = &reliabilityTally{measured: 2, unreadable: 8, titles: map[string]struct{}{"a": {}, "b": {}}, uploads: map[string]struct{}{}}
	tallies["good"] = &reliabilityTally{measured: 10, titles: map[string]struct{}{"a": {}, "b": {}}, uploads: map[string]struct{}{}}
	groups := finalizeReliabilityGroups(tallies)
	seen := map[string]int{}
	for _, group := range groups {
		seen[group.Name] = group.Rank
	}
	if seen["good"] != 1 || seen["bad"] != -1 {
		t.Fatalf("ranked groups missing from capped list: %+v", seen)
	}
	if len(groups) != reliabilityGroupLimit {
		t.Fatalf("len = %d, want %d", len(groups), reliabilityGroupLimit)
	}
}
