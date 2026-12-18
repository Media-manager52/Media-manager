package stremio

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	// ErrPremeasureBusy refuses a single-title retry while a nightly run or
	// another retry holds the premeasure gate.
	ErrPremeasureBusy = errors.New("another premeasure run is busy")
	// ErrPremeasureProfile is returned for an unknown streaming profile.
	ErrPremeasureProfile = errors.New("unknown streaming profile")
	// ErrPremeasureTarget is returned when the title fields do not describe one
	// catalog title for that profile.
	ErrPremeasureTarget = errors.New("invalid streaming title")
)

// PremeasureRetryInput names one title to premeasure now on a profile.
type PremeasureRetryInput struct {
	Profile string `json:"profile"`
	IMDb    string `json:"imdb"`
	Kind    string `json:"kind,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
}

// PremeasureRetryResult is what one single-title retry found, in plain Danish.
type PremeasureRetryResult struct {
	IMDb    string `json:"imdb"`
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason"`
	Release string `json:"release,omitempty"`
	Limited bool   `json:"limited,omitempty"`
}

// RetryPremeasure measures one missing title now, outside the nightly report.
// It ignores the recent-check shortcut, waits for the Playback Shield, uses
// the night run's remaining explore budget and refuses while a run is busy.
func (server *Server) RetryPremeasure(ctx context.Context, input PremeasureRetryInput) (PremeasureRetryResult, error) {
	if server == nil {
		return PremeasureRetryResult{}, ErrPremeasureProfile
	}
	var a *addon
	for _, profile := range server.profiles {
		if profile != nil && profile.profileID() == input.Profile {
			a = profile
			break
		}
	}
	if a == nil || a.usenet == nil {
		return PremeasureRetryResult{}, ErrPremeasureProfile
	}
	imdb := strings.TrimSpace(input.IMDb)
	if !imdbIDPattern.MatchString(imdb) {
		return PremeasureRetryResult{}, ErrPremeasureTarget
	}
	item, hasItem := a.currentSnapshot().Lookup(imdb)
	kind := strings.TrimSpace(input.Kind)
	if kind == "" {
		kind = "movie"
		if hasItem && item.Type != "" {
			kind = item.Type
		}
	}
	if kind != "movie" && kind != "series" {
		return PremeasureRetryResult{}, ErrPremeasureTarget
	}
	if hasItem && item.Type != "" && item.Type != kind {
		return PremeasureRetryResult{}, ErrPremeasureTarget
	}
	if kind == "movie" {
		if input.Season != 0 || input.Episode != 0 {
			return PremeasureRetryResult{}, ErrPremeasureTarget
		}
	} else if input.Season < 0 || input.Season > 999 || input.Episode < 0 || input.Episode > 9999 {
		return PremeasureRetryResult{}, ErrPremeasureTarget
	}
	t := target{Kind: kind, IMDb: imdb, Season: input.Season, Episode: input.Episode}
	if kind == "series" {
		t.Season, t.Episode = effectiveEpisode(t.Season, t.Episode)
	}
	if !a.kidsAllowed(t) {
		return PremeasureRetryResult{}, ErrPremeasureTarget
	}
	film := premeasureFilm{ID: imdb, Kind: kind, Season: t.Season, Episode: t.Episode}
	if hasItem {
		film.Name, film.Language = item.Name, item.Language
	}
	if !a.premeasureGate.TryLock() {
		return PremeasureRetryResult{}, ErrPremeasureBusy
	}
	defer a.premeasureGate.Unlock()
	if !a.waitForPlaybackShield(ctx, time.Time{}) {
		if err := ctx.Err(); err != nil {
			return PremeasureRetryResult{}, err
		}
		return PremeasureRetryResult{}, context.Canceled
	}
	if u := a.usenet; u != nil && u.exploreLeft.Load() > 0 {
		if u.exploreGroups == nil {
			u.exploreGroups = a.loadExploreGroups(ctx)
		}
		u.exploreReliability = a.loadReliabilityRanks(ctx)
	}
	var result premeasureResult
	if a.cfg.KidsMode {
		result = a.premeasureOneWith(ctx, film, true)
	} else {
		result = a.premeasureOneMainWith(ctx, film, true)
	}
	return PremeasureRetryResult{
		IMDb: result.IMDb, Name: film.Name, Kind: kind, Season: result.Season, Episode: result.Episode,
		Outcome: result.Outcome, Reason: result.Reason, Release: result.Release, Limited: result.Limited,
	}, nil
}
