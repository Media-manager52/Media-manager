package postgres

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAltMountProgressKeepsStageValidAndWithinTheColumn(t *testing.T) {
	percent := 74
	// An ASCII letter then two-byte characters: a byte cut at 64 splits one.
	long := "a" + strings.Repeat("ø", 70)
	gotPercent, gotStage := altMountProgress(AltMountQueueObservation{Percentage: &percent, Stage: "  " + long + "  "})
	if gotPercent == nil || *gotPercent != 74 {
		t.Fatalf("percent=%v, want 74", gotPercent)
	}
	if gotStage == nil || !utf8.ValidString(*gotStage) || utf8.RuneCountInString(*gotStage) != 64 {
		t.Fatalf("stage must be valid UTF-8 and exactly 64 characters, got %q", derefString(gotStage))
	}

	_, invalid := altMountProgress(AltMountQueueObservation{Stage: "Download\xffing"})
	if invalid == nil || *invalid != "Downloading" {
		t.Fatalf("invalid bytes must be dropped, got %q", derefString(invalid))
	}

	outOfRange := 101
	noPercent, blank := altMountProgress(AltMountQueueObservation{Percentage: &outOfRange, Stage: "   "})
	if noPercent != nil || blank != nil {
		t.Fatalf("out-of-range percent and blank stage must be absent, got %v %v", noPercent, blank)
	}
}

func derefString(value *string) string {
	if value == nil {
		return "<nil>"
	}
	return *value
}
