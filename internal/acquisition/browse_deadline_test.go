package acquisition

import (
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestWaitForBrowseProvidersStopsAtSoftDeadlineWithDanish(t *testing.T) {
	previousSoft, previousHard := browseSoftDeadline, browseDanishDeadline
	browseSoftDeadline, browseDanishDeadline = 40*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { browseSoftDeadline, browseDanishDeadline = previousSoft, previousHard })
	never := make(chan struct{})
	started := time.Now()
	waitForBrowseProviders(never, started, func() bool { return false })
	if elapsed := time.Since(started); elapsed < 40*time.Millisecond || elapsed > 200*time.Millisecond {
		t.Fatalf("with Danish releases the list waited %v", elapsed)
	}
	started = time.Now()
	waitForBrowseProviders(never, started, func() bool { return true })
	if elapsed := time.Since(started); elapsed < 400*time.Millisecond {
		t.Fatalf("without Danish releases the list stopped after %v", elapsed)
	}
	done := make(chan struct{})
	close(done)
	started = time.Now()
	waitForBrowseProviders(done, started, func() bool { return true })
	if elapsed := time.Since(started); elapsed > 20*time.Millisecond {
		t.Fatalf("all providers answered but the list waited %v", elapsed)
	}
}

func TestHasDanishCandidate(t *testing.T) {
	danish := browseCandidate{release: BrowseRelease{Facts: []releases.Fact{{Name: "subtitle_languages", Values: []string{"en", "da"}, State: releases.FactObserved}}}}
	audio := browseCandidate{release: BrowseRelease{Facts: []releases.Fact{{Name: "audio_languages", Values: []string{"da"}, State: releases.FactInferred}}}}
	english := browseCandidate{release: BrowseRelease{Facts: []releases.Fact{{Name: "subtitle_languages", Values: []string{"en"}, State: releases.FactObserved}}}}
	if !hasDanishCandidate([]browseCandidate{english, danish}) || !hasDanishCandidate([]browseCandidate{audio}) || hasDanishCandidate([]browseCandidate{english}) {
		t.Fatal("Danish evidence not recognised")
	}
}

func TestProviderAnswerIsReusedWithNewExpiry(t *testing.T) {
	service := &BrowseService{}
	in := BrowseInput{Kind: catalog.KindMovie, IMDb: "tt0133093", Title: "The Matrix", Year: 1999}
	p1 := postgres.Integration{ID: uuid.NewV7(), Name: "A", Kind: "newznab", Config: []byte(`{"base_url":"https://a"}`)}
	p2 := postgres.Integration{ID: uuid.NewV7(), Name: "B", Kind: "newznab", Config: []byte(`{"base_url":"https://b"}`)}
	old := time.Now().Add(time.Hour)
	service.storeProviderAnswer(p1, in, BrowseProvider{Name: "A", State: "complete"}, []browseCandidate{{choice: browseChoice{expires: old}, release: BrowseRelease{Title: "The.Matrix.1999.1080p"}}})
	fresh := time.Now().Add(6 * time.Hour)
	answer, ok := service.providerAnswer(p1, in, fresh)
	if !ok || len(answer.candidates) != 1 || !answer.candidates[0].choice.expires.Equal(fresh) {
		t.Fatalf("answer=%+v ok=%v", answer, ok)
	}
	if _, ok := service.providerAnswer(p2, in, fresh); ok {
		t.Fatal("another provider's answer was reused")
	}
	other := in
	other.Year = 2003
	if _, ok := service.providerAnswer(p1, other, fresh); ok {
		t.Fatal("another title's answer was reused")
	}
	changed := p1
	changed.Config = []byte(`{"base_url":"https://a","api":"new"}`)
	if _, ok := service.providerAnswer(changed, in, fresh); ok {
		t.Fatal("an answer from before a configuration change was reused")
	}
}
