package httpapi

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

func TestWeeklySummaryViewMapsCountsAndTopTitles(t *testing.T) {
	since := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	view := weeklySummaryViewFrom(streamingstore.WeeklySummary{
		Since: since, Until: since.Add(7 * 24 * time.Hour), Plays: 12, WatchedSeconds: 25200,
		TopTitles: []streamingstore.WeeklySummaryTitle{{Title: "Frost", Kind: "movie", Plays: 5}},
		Failures:  3, TopFailureReason: "unknown", TopFailureCount: 2, ProblemReports: 4, SelfHealed: 1,
	})
	if view.Plays != 12 || view.WatchedSeconds != 25200 {
		t.Fatalf("plays/watched = %d/%d", view.Plays, view.WatchedSeconds)
	}
	if view.Failures != 3 || view.TopFailureReason != "unknown" || view.TopFailureCount != 2 {
		t.Fatalf("failures = %+v", view)
	}
	if view.ProblemReports != 4 || view.SelfHealed != 1 {
		t.Fatalf("reports = %+v", view)
	}
	if len(view.TopTitles) != 1 || view.TopTitles[0].Title != "Frost" || view.TopTitles[0].Plays != 5 {
		t.Fatalf("top titles = %+v", view.TopTitles)
	}
}

func TestWeeklySummaryViewKeepsEmptyTopTitlesAsArray(t *testing.T) {
	view := weeklySummaryViewFrom(streamingstore.WeeklySummary{})
	if view.TopTitles == nil || len(view.TopTitles) != 0 {
		t.Fatalf("top titles = %#v", view.TopTitles)
	}
}
