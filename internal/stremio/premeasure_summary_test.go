package stremio

import (
	"testing"
	"time"
)

func TestSummarizePremeasureRun(t *testing.T) {
	finished := time.Date(2026, 12, 16, 3, 45, 0, 0, time.UTC)
	missing := func(reason string, attempts ...premeasureAttempt) premeasureResult {
		return premeasureResult{Outcome: premeasureMissing, Reason: reason, Attempts: attempts}
	}
	covered := func() premeasureResult {
		return premeasureResult{Outcome: premeasureCovered, Reason: "Udgave med dansk tale målt og klargjort i nat"}
	}
	failedAttempt := premeasureAttempt{Release: "Film", Indexer: "One", Result: attemptFailedPrefix + "boom"}
	cases := []struct {
		name string
		run  premeasureReport
		want *PremeasureRunSummary
	}{
		{
			name: "empty",
			run:  premeasureReport{},
			want: nil,
		},
		{
			name: "only deferrals",
			run: premeasureReport{
				Started: finished.Add(-time.Hour), Finished: finished, Total: 2, Missing: 2,
				Films: []premeasureResult{
					missing(premeasureShieldDeferredReason),
					missing("Udsat, fordi afspilningsskjoldet var aktivt", failedAttempt),
				},
			},
			want: &PremeasureRunSummary{ShieldSkipped: 2, Finished: &finished},
		},
		{
			name: "mixed",
			run: premeasureReport{
				Started: finished.Add(-time.Hour), Finished: finished, Total: 6, Covered: 2, Missing: 4,
				Films: []premeasureResult{
					covered(),
					covered(),
					missing(premeasureShieldDeferredReason),
					missing("Alle 1 lovende udgaver prøvet: 1 kunne ikke klargøres", failedAttempt),
					missing("Søgningen hos indexerne fejlede"),
					missing("Ingen udgaver fundet hos indexerne"),
				},
			},
			want: &PremeasureRunSummary{Ready: 2, ShieldSkipped: 1, Failed: 2, Finished: &finished},
		},
		{
			name: "all failed",
			run: premeasureReport{
				Started: finished.Add(-time.Hour), Finished: finished, Total: 3, Missing: 3,
				Films: []premeasureResult{
					missing("Klargøringen af topkandidaterne fejlede"),
					missing("Søgningen hos indexerne fejlede"),
					missing("Alle 1 lovende udgaver prøvet: 1 kunne ikke klargøres", failedAttempt),
				},
			},
			want: &PremeasureRunSummary{Failed: 3, Finished: &finished},
		},
		{
			name: "running run has no finished time",
			run: premeasureReport{
				Started: finished.Add(-time.Minute), Running: true, Total: 1, Covered: 1,
				Films: []premeasureResult{covered()},
			},
			want: &PremeasureRunSummary{Ready: 1, Running: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := summarizePremeasureRun(tc.run)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("summary = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("summary = nil")
			}
			if got.Ready != tc.want.Ready || got.ShieldSkipped != tc.want.ShieldSkipped || got.Failed != tc.want.Failed || got.Running != tc.want.Running {
				t.Fatalf("summary = %+v, want %+v", got, tc.want)
			}
			if tc.want.Finished == nil && got.Finished != nil || tc.want.Finished != nil && (got.Finished == nil || !got.Finished.Equal(*tc.want.Finished)) {
				t.Fatalf("finished = %v, want %v", got.Finished, tc.want.Finished)
			}
		})
	}
}

func TestShieldDeferralsAreNeverCountedAsFailures(t *testing.T) {
	report := premeasureReport{
		Started: time.Now().Add(-time.Hour),
		Missing: 1,
		Films: []premeasureResult{{
			Outcome: premeasureMissing, Reason: premeasureShieldDeferredReason,
			Attempts: []premeasureAttempt{{Result: attemptFailedPrefix + "Klargøringen fejlede"}},
		}},
	}
	summary := summarizePremeasureRun(report)
	if summary == nil || summary.ShieldSkipped != 1 || summary.Failed != 0 {
		t.Fatalf("summary = %+v", summary)
	}
}
