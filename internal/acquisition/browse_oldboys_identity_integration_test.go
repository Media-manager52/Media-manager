package acquisition

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/oldboyscredentials"
	"github.com/media-manager/media-manager/internal/releases"
)

func TestOldBoysWrongMovieChoiceIsRejectedBeforeGrabAfterRestart(t *testing.T) {
	store := openMovieSearchTestStore(t)
	ctx := context.Background()
	vault, err := oldboyscredentials.New(store, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	status, err := vault.Save(ctx, oldboyscredentials.Credentials{APIToken: "fixture-api", PassKey: "fixture-pid", RSSKey: "fixture-rid"})
	if err != nil {
		t.Fatal(err)
	}
	attempt, err := store.PrepareOldBoysCommission(ctx, *status.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	native, err := store.CompleteOldBoysCommission(ctx, attempt, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	search := &SearchService{Store: store, Scheduler: indexers.NewScheduler(1, store), OldBoysCredentials: vault, Transport: oldBoysAcquisitionTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("provider must not be contacted for another film")
	})}
	id := uuid.NewV4().String()
	old := browseChoice{
		input:       BrowseInput{Kind: catalog.KindMovie, IMDb: "tt2321555", Title: "The Cat in the Hat", Year: 2026},
		integration: native,
		observation: releases.Observation{ParseVersion: "oldboys-v1", NativeGUID: "123", Title: "The.Cat.in.the.Hat.2003.DANiSH.1080p.WEB-DL"},
		expires:     time.Now().Add(time.Hour),
	}
	service := &BrowseService{Search: search, choices: map[string]browseChoice{id: old}}
	service.persistChoices(ctx, service.choices)
	for _, current := range []*BrowseService{service, {Search: search}} {
		if _, _, _, err := current.Download(ctx, id); !errors.Is(err, ErrBrowseExpired) {
			t.Fatalf("wrong movie choice was not rejected: %v", err)
		}
	}
	wrongSeries := old
	wrongSeries.input = BrowseInput{Kind: catalog.KindSeries, IMDb: "tt0299375", Title: "Robinson Ekspeditionen", Year: 1998, Season: 1, Episode: 1}
	wrongSeries.observation.Title = "Robinson.Ekspeditionen.Planken.Ud.S01.DANISH.1080p.WEB"
	token := uuid.NewV4().String()
	service.choices = map[string]browseChoice{token: wrongSeries}
	service.persistChoices(ctx, service.choices)
	for _, current := range []*BrowseService{service, {Search: search}} {
		if _, _, _, err := current.Download(ctx, token); !errors.Is(err, ErrBrowseExpired) {
			t.Fatalf("spin-off choice was not rejected: %v", err)
		}
	}
	if calls != 0 {
		t.Fatalf("wrong movie reached provider %d times", calls)
	}
}
