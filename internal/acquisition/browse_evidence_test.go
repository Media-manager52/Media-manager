package acquisition

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
	"uuid"
)

func TestCachedLanguagesFollowOnlyTheExactChoice(t *testing.T) {
	a := browseChoice{integration: postgres.Integration{ID: uuid.NewV7()}, observation: releases.Observation{NativeGUID: "one"}}
	b := a
	b.integration.ID = uuid.NewV7()
	s := &BrowseService{choices: map[string]browseChoice{"a": a, "b": b, "new-a": a}}
	o := releases.Observation{NativeGUID: "one", Title: "stale", Facts: []releases.Fact{
		{Name: "audio_languages", State: releases.FactObserved, Values: []string{"da"}},
		{Name: "size", State: releases.FactObserved, Values: []string{"999"}}}}
	s.storeDetail(detailProvider(a.integration)+"|one", o, time.Now().Add(time.Hour))
	result := BrowseResult{Releases: []BrowseRelease{{ID: "a", Title: "fresh"}, {ID: "b"}, {ID: "new-a"}}}
	out := s.streamEvidence(t.Context(), filterBrowseGrabBudgets(result, nil, nil), false)
	r := out.Releases
	if r[0].Title != "fresh" || len(r[0].Facts) != 1 || measuredValues(r[0].Facts, "audio_languages") != "da" || len(r[1].Facts) != 0 || len(result.Releases[0].Facts) != 0 {
		t.Fatal(out)
	}
	if r[0].UploadKey == "" || r[0].UploadKey == r[1].UploadKey || r[0].UploadKey != r[2].UploadKey {
		t.Fatal("unstable or shared upload key")
	}
	r[0].Facts[0].Values[0] = "en"
	if measuredValues(r[2].Facts, "audio_languages") != "da" {
		t.Fatal("cached NFO was mutated")
	}
}

func TestAudioLookupWithKnownSubtitles(t *testing.T) {
	c, err := newznab.New(newznab.Config{IndexerID: uuid.NewV7().String(), BaseURL: "https://api.omgwtfnzbs.org/api", APIKey: "test", Timeout: time.Second}, indexers.NewScheduler(1, nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	y := uint16(2020)
	media := catalog.MediaItem{Kind: catalog.KindMovie, Title: "Example", Year: &y}
	in := BrowseInput{Kind: catalog.KindMovie, Title: "Example", Year: y}
	o := releases.Observation{NativeGUID: "KYqXlQ", Title: "Example.2020.1080p.WEB-DL", Facts: []releases.Fact{{Name: "subtitle_languages", State: releases.FactObserved, Values: []string{"da"}}}}
	s := &BrowseService{}
	pick := func() bool {
		_, ok := s.selectDetail([]releases.Observation{o}, media, in, "one", time.Now(), c)
		return ok
	}
	if !pick() {
		t.Fatal("known subtitles hid the missing audio")
	}
	o.Facts = append(o.Facts, releases.Fact{Name: "audio_languages", State: releases.FactObserved, Values: []string{"de"}})
	if pick() {
		t.Fatal("an unnecessary request would be issued")
	}
}

func TestTrackVerdictDoesNotLearnFromGuesses(t *testing.T) {
	for _, tc := range []struct {
		m         MeasuredMedia
		da, known bool
	}{
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "da"}}}, true, true},
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "da", Extra: true}, {Language: "fr"}}}, false, true},
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "fr"}, {}}, NFOAudio: []string{"da"}}, false, false},
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "en"}}, NFOAudio: []string{"da"}}, false, false},
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "da", Extra: true}}}, false, false},
		{MeasuredMedia{Audio: []MeasuredAudio{{Language: "und"}}}, false, false},
	} {
		if da, known := tc.m.TrackVerdict(); da != tc.da || known != tc.known {
			t.Errorf("%v => %v,%v", tc.m, da, known)
		}
	}
}

func TestGrabMeterOnlyCountsAnAdmittedRetrieval(t *testing.T) {
	b := &BackgroundPreparation{}
	guard := b.requestGuard(func(context.Context) error { return errors.New("configuration changed") })
	if guard(t.Context()) == nil || b.Requested() {
		t.Fatal("reserved for a rejected request")
	}
	guard = b.requestGuard(func(context.Context) error { return nil })
	for range 2 {
		if guard(t.Context()) != nil || !b.Requested() {
			t.Fatal("no retrieval recorded")
		}
	}
}
