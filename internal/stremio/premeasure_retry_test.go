package stremio

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRetryPremeasureRefusesWhileNightlyRunIsBusy(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	shield.pause(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		a.premeasurePass(ctx, time.Time{})
		close(done)
	}()
	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("the night run never reached the Playback Shield")
	}
	server := &Server{profiles: []*addon{a}}
	if _, err := server.RetryPremeasure(context.Background(), PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "movie"}); !errors.Is(err, ErrPremeasureBusy) {
		t.Fatalf("err = %v, want ErrPremeasureBusy", err)
	}
	cancel()
	shield.resume()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the night run did not stop")
	}
}

func TestRetryPremeasureForcesMeasureAndCoversWithDanishReason(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	film := a.premeasureFilms()[0]
	u := a.usenet
	u.rememberChecked(premeasureResult{IMDb: film.ID, Name: film.Name, Outcome: premeasureMissing, Reason: "Ingen udgaver fundet hos indexerne"})
	film.Phase = phaseHomeRows
	if earlier, ok := u.premeasureShortcut(film, time.Now()); !ok || earlier.Outcome != premeasureMissing {
		t.Fatalf("expected a recent missing shortcut, got %+v ok=%v", earlier, ok)
	}
	server := &Server{profiles: []*addon{a}}
	result, err := server.RetryPremeasure(context.Background(), PremeasureRetryInput{Profile: "kids", IMDb: film.ID, Kind: "movie"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != premeasureCovered || result.Reason == "" || len(m.prepares) != 1 || m.prepares[0] != idDanish {
		t.Fatalf("result = %+v prepares = %v", result, m.prepares)
	}
	if result.Kind != "movie" || result.IMDb != film.ID {
		t.Fatalf("result identity = %+v", result)
	}
}

func TestRetryPremeasureUsesTheExploreBudget(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idWeb, Title: "Film.2019.1080p.WEB-DL-W", Indexer: "One"}},
		audio:    map[string][]string{idWeb: {"en"}},
	}
	a := newPremeasureAddon(t, m, "en")
	a.usenet.exploreLeft.Store(1)
	server := &Server{profiles: []*addon{a}}
	input := PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "movie"}
	first, err := server.RetryPremeasure(context.Background(), input)
	if err != nil || first.Outcome != premeasureMissing || len(m.prepares) != 1 || a.usenet.exploreLeft.Load() != 0 ||
		!strings.Contains(first.Reason, "den mest sandsynlige blev målt") {
		t.Fatalf("first = %+v err=%v prepares=%v budget=%d", first, err, m.prepares, a.usenet.exploreLeft.Load())
	}
	second, err := server.RetryPremeasure(context.Background(), input)
	if err != nil || second.Outcome != premeasureMissing || len(m.prepares) != 1 || a.usenet.exploreLeft.Load() != 0 {
		t.Fatalf("second = %+v err=%v prepares=%v budget=%d", second, err, m.prepares, a.usenet.exploreLeft.Load())
	}
}

func TestRetryPremeasureWaitsForPlaybackShield(t *testing.T) {
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	shield := newFakePlaybackShield()
	a.playback = &playbackTracker{shield: shield, now: time.Now}
	shield.pause(1)
	server := &Server{profiles: []*addon{a}}
	type outcome struct {
		result PremeasureRetryResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := server.RetryPremeasure(context.Background(), PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "movie"})
		done <- outcome{result, err}
	}()
	select {
	case <-shield.entered:
	case <-time.After(time.Second):
		t.Fatal("retry did not wait for the Playback Shield")
	}
	if len(m.prepares) != 0 {
		t.Fatalf("prepared while streams were active: %v", m.prepares)
	}
	shield.resume()
	select {
	case got := <-done:
		if got.err != nil || got.result.Outcome != premeasureCovered || len(m.prepares) != 1 {
			t.Fatalf("result = %+v err=%v prepares=%v", got.result, got.err, m.prepares)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("retry did not resume after streams stopped")
	}
}

func TestRetryPremeasureValidatesProfileAndTarget(t *testing.T) {
	a := newPremeasureAddon(t, &premeasureMM{}, "en")
	server := &Server{profiles: []*addon{a}}
	cases := []struct {
		input PremeasureRetryInput
		want  error
	}{
		{PremeasureRetryInput{Profile: "main", IMDb: "tt0000001"}, ErrPremeasureProfile},
		{PremeasureRetryInput{Profile: "kids", IMDb: "bad"}, ErrPremeasureTarget},
		{PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "book"}, ErrPremeasureTarget},
		{PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "movie", Season: 1}, ErrPremeasureTarget},
		{PremeasureRetryInput{Profile: "kids", IMDb: "tt0000001", Kind: "series", Season: 1, Episode: 10000}, ErrPremeasureTarget},
	}
	for _, tc := range cases {
		if _, err := server.RetryPremeasure(context.Background(), tc.input); !errors.Is(err, tc.want) {
			t.Fatalf("%+v: err = %v, want %v", tc.input, err, tc.want)
		}
	}
}
