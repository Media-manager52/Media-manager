package stremio

import (
	"strings"
	"time"
)

// premeasureShieldDeferredReason marks a title the night run left for the
// next night because the Playback Shield was active.
const premeasureShieldDeferredReason = "Udsat, fordi afspilningsskjoldet var aktivt"

// premeasureInterruptedBeforeReason marks a title the run never reached.
const premeasureInterruptedBeforeReason = "Kørslen blev afbrudt, før filmen kom til"

// PremeasureRunSummary is the owner's compact answer to what the last night
// run did. It is derived read-only from the same premeasure report as
// PremeasureSummary, so Ready and the waiting count never disagree.
type PremeasureRunSummary struct {
	// Ready is how many titles have a ready upload now.
	Ready int `json:"ready"`
	// ShieldSkipped is how many titles were skipped because the Playback
	// Shield was active. They are never counted as failed.
	ShieldSkipped int `json:"shield_skipped"`
	// Failed is how many titles failed to prepare or search.
	Failed int `json:"failed"`
	// Running is true while the run is still going.
	Running bool `json:"running"`
	// Finished is when the run last finished; absent while it runs or when
	// it was interrupted by a shutdown.
	Finished *time.Time `json:"finished,omitempty"`
}

// summarizePremeasureRun builds the run summary from an existing report.
// It returns nil when no run has been recorded yet, so the page can hide the
// card instead of showing an empty state.
func summarizePremeasureRun(report premeasureReport) *PremeasureRunSummary {
	if report.Started.IsZero() && report.Finished.IsZero() && !report.Running &&
		report.Total == 0 && report.Covered == 0 && report.Missing == 0 && len(report.Films) == 0 {
		return nil
	}
	summary := &PremeasureRunSummary{Ready: report.Covered, Running: report.Running}
	if !report.Finished.IsZero() {
		finished := report.Finished
		summary.Finished = &finished
	}
	covered := 0
	for _, film := range report.Films {
		if coveredOutcome(film.Outcome) {
			covered++
			continue
		}
		if film.Outcome == premeasureMissing && shieldDeferredFilm(film) {
			summary.ShieldSkipped++
			continue
		}
		if film.Outcome == premeasureMissing && failedPremeasureFilm(film) {
			summary.Failed++
		}
	}
	// Reports written by older runs may only carry the films, not Covered.
	if report.Covered == 0 && covered > 0 {
		summary.Ready = covered
	}
	return summary
}

// shieldDeferredFilm reports whether the film was skipped because the
// Playback Shield was active. It is checked before failure so a deferred
// title is never counted as failed.
func shieldDeferredFilm(film premeasureResult) bool {
	reason := strings.ToLower(strings.TrimSpace(film.Reason))
	return reason == strings.ToLower(premeasureShieldDeferredReason) ||
		strings.Contains(reason, "afspilningsskjold") ||
		strings.Contains(reason, "playback shield") ||
		strings.Contains(reason, "shield")
}

// failedPremeasureFilm reports whether a missing film failed, either while
// preparing an upload or while searching the indexers.
func failedPremeasureFilm(film premeasureResult) bool {
	for _, attempt := range film.Attempts {
		if strings.HasPrefix(attempt.Result, attemptFailedPrefix) {
			return true
		}
	}
	reason := strings.ToLower(strings.TrimSpace(film.Reason))
	for _, marker := range []string{"fejlede", "kunne ikke klargøres", "kunne ikke starte", "mislykkedes"} {
		if strings.Contains(reason, marker) {
			return true
		}
	}
	return false
}
