package httpapi

import (
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

type weeklySummaryTitleView struct {
	Title string `json:"title"`
	Kind  string `json:"kind,omitempty"`
	Plays int    `json:"plays"`
}

// weeklySummaryView is the last seven days on the overview: plays, estimated
// watch time, top titles, failed sessions and problem reports.
type weeklySummaryView struct {
	Since            time.Time                `json:"since"`
	Until            time.Time                `json:"until"`
	Plays            int                      `json:"plays"`
	WatchedSeconds   int64                    `json:"watched_seconds"`
	TopTitles        []weeklySummaryTitleView `json:"top_titles"`
	Failures         int                      `json:"failures"`
	TopFailureReason string                   `json:"top_failure_reason,omitempty"`
	TopFailureCount  int                      `json:"top_failure_count,omitempty"`
	ProblemReports   int                      `json:"problem_reports"`
	SelfHealed       int                      `json:"self_healed"`
}

func weeklySummaryViewFrom(summary streamingstore.WeeklySummary) weeklySummaryView {
	titles := make([]weeklySummaryTitleView, 0, len(summary.TopTitles))
	for _, title := range summary.TopTitles {
		titles = append(titles, weeklySummaryTitleView{Title: title.Title, Kind: title.Kind, Plays: title.Plays})
	}
	return weeklySummaryView{
		Since: summary.Since, Until: summary.Until, Plays: summary.Plays, WatchedSeconds: summary.WatchedSeconds, TopTitles: titles,
		Failures: summary.Failures, TopFailureReason: summary.TopFailureReason, TopFailureCount: summary.TopFailureCount,
		ProblemReports: summary.ProblemReports, SelfHealed: summary.SelfHealed,
	}
}

func (s *Server) weeklySummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.store.WeeklySummary(r.Context(), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "overview_unavailable", "the weekly summary could not be read")
		return
	}
	writeJSON(w, http.StatusOK, dataEnvelope{Data: weeklySummaryViewFrom(summary)})
}
