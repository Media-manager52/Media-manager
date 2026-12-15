package streamingstore

import (
	"testing"
	"time"
)

func TestWeeklySummarySinceIsSevenDays(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if got, want := weeklySummarySince(now), now.Add(-7*24*time.Hour); !got.Equal(want) {
		t.Fatalf("weeklySummarySince(%s) = %s, want %s", now, got, want)
	}
}

func TestWatchedSecondsUsesPositionShare(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		duration       float64
		position, size int64
		want           float64
	}{
		{duration: 3600, position: 0, size: 1000, want: 0},
		{duration: 3600, position: 500, size: 1000, want: 1800},
		{duration: 3600, position: 1000, size: 1000, want: 3600},
		{duration: 3600, position: 2000, size: 1000, want: 3600},
		{duration: 3600, position: 1, size: 0, want: 3600},
		{duration: 0, position: 500, size: 1000, want: 0},
	} {
		if got := watchedSeconds(c.duration, c.position, c.size); got != c.want {
			t.Errorf("watchedSeconds(%v, %d, %d) = %v, want %v", c.duration, c.position, c.size, got, c.want)
		}
	}
}

func TestSummarizePlaysCountsAndRanksTopTitles(t *testing.T) {
	t.Parallel()
	rows := []playbackSummaryRow{
		{DurationSeconds: 3600, PositionBytes: 500, SizeBytes: 1000, Title: "Frost", Kind: "movie"},
		{DurationSeconds: 3600, PositionBytes: 1000, SizeBytes: 1000, Title: "Frost", Kind: "movie"},
		{DurationSeconds: 1800, PositionBytes: 1800, SizeBytes: 1800, Title: "Frost", Kind: "movie"},
		{DurationSeconds: 60, PositionBytes: 60, SizeBytes: 60, Title: "Alene hjemme", Kind: "movie"},
		{DurationSeconds: 60, PositionBytes: 60, SizeBytes: 60, Title: "B", Kind: "series"},
		{DurationSeconds: 60, PositionBytes: 60, SizeBytes: 60, Title: "C", Kind: "movie"},
		{DurationSeconds: 60, PositionBytes: 60, SizeBytes: 60, Title: "D", Kind: "movie"},
		{DurationSeconds: 60, PositionBytes: 60, SizeBytes: 60, Title: "E", Kind: "movie"},
	}
	plays, watched, top := summarizePlays(rows)
	if plays != 8 {
		t.Fatalf("plays = %d, want 8", plays)
	}
	if watched != 7500 {
		t.Fatalf("watched = %d, want 7500", watched)
	}
	if len(top) != weeklySummaryTopTitles {
		t.Fatalf("top length = %d, want %d: %+v", len(top), weeklySummaryTopTitles, top)
	}
	if top[0] != (WeeklySummaryTitle{Title: "Frost", Kind: "movie", Plays: 3}) {
		t.Fatalf("top[0] = %+v", top[0])
	}
	for index, title := range []string{"Alene hjemme", "B", "C", "D"} {
		if top[index+1].Title != title {
			t.Fatalf("top[%d] = %+v, want %q", index+1, top[index+1], title)
		}
	}
}

func TestSummarizePlaysKeepsUntitledRowsOutOfTopList(t *testing.T) {
	t.Parallel()
	rows := []playbackSummaryRow{{DurationSeconds: 10, PositionBytes: 10, SizeBytes: 10, Title: "  "}}
	plays, watched, top := summarizePlays(rows)
	if plays != 1 || watched != 10 || len(top) != 0 {
		t.Fatalf("plays=%d watched=%d top=%+v", plays, watched, top)
	}
	if top == nil {
		t.Fatal("top titles must be an empty array, not nil")
	}
}

func TestSummarizeFailuresPicksMostCommonReason(t *testing.T) {
	t.Parallel()
	total, reason, count := summarizeFailures(map[string]int{"b": 2, "a": 2, "c": 1})
	if total != 5 || reason != "a" || count != 2 {
		t.Fatalf("summarizeFailures = %d, %q, %d", total, reason, count)
	}
	total, reason, count = summarizeFailures(nil)
	if total != 0 || reason != "" || count != 0 {
		t.Fatalf("empty summarizeFailures = %d, %q, %d", total, reason, count)
	}
}
