package acquisition

import (
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

func TestHasProviderLanguageEvidenceRequiresTheRequiredLanguage(t *testing.T) {
	t.Parallel()
	englishAudio := releases.Observation{Facts: []releases.Fact{{Name: "audio_languages", Values: []string{"en"}, State: releases.FactObserved}}}
	if hasProviderLanguageEvidence(englishAudio, []string{"da"}) {
		t.Fatal("unrelated English audio must not skip the NFO check for Danish")
	}
	danishSubs := releases.Observation{Facts: []releases.Fact{{Name: "subtitle_languages", Values: []string{"da"}, State: releases.FactObserved}}}
	if !hasProviderLanguageEvidence(danishSubs, []string{"da"}) {
		t.Fatal("observed Danish subtitles must skip the NFO check")
	}
	danishHint := releases.Observation{Title: "Movie.DANiSH.1080p.WEB", ObservedAt: time.Unix(1, 0).UTC()}
	if !hasProviderLanguageEvidence(danishHint, []string{"da"}) {
		t.Fatal("a Danish title hint must still count as required-language evidence")
	}
}
