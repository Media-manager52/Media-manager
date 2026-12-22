package stremio

import (
	"context"
	"time"
)

// Tonight's premeasure: the owner can ask for the episodes airing today
// (Europe/Copenhagen) on the family's watchlists to be prepared now, before
// the nightly run. It queues only those titles, reuses the nightly premeasure
// path (search pacing, indexer reserve and the remaining explore budget) and
// does nothing while the Playback Shield is active. A manual trigger is
// rate-limited to one accepted queue per minute so repeated clicks cannot
// duplicate work.

const (
	// PremeasureTonightQueued means work was queued for the returned title count.
	PremeasureTonightQueued = "queued"
	// PremeasureTonightAlreadyReady means every tonight title was already
	// ready.
	PremeasureTonightAlreadyReady = "already_ready"
	// PremeasureTonightNothing means no series on the watchlists airs tonight.
	PremeasureTonightNothing = "nothing_tonight"
	// PremeasureTonightWaitingForShield means playback is active, so no new
	// work was started.
	PremeasureTonightWaitingForShield = "waiting_for_shield"
	// PremeasureTonightRateLimited means a trigger was accepted less than a
	// minute ago and this click was ignored.
	PremeasureTonightRateLimited = "rate_limited"
)

const premeasureTonightCooldown = time.Minute

// premeasureTonightSaved is every saved title of a large family: only the
// series airing today are queued, and films must not crowd them out.
const premeasureTonightSaved = 5000

// PremeasureTonightResult is what a "Klargør til i aften" click did.
type PremeasureTonightResult struct {
	Status string `json:"status"`
	Queued int    `json:"queued"`
}

type premeasureTonightProfileWork struct {
	a     *addon
	films []premeasureFilm
}

// PremeasureTonight queues tonight's airing watchlist episodes for premeasure
// without waiting for them. It is a no-op while the Playback Shield is
// active, refuses while a nightly run or another premeasure is busy, and
// ignores repeated triggers within a minute.
func (server *Server) PremeasureTonight(ctx context.Context) (PremeasureTonightResult, error) {
	if server == nil {
		return PremeasureTonightResult{Status: PremeasureTonightAlreadyReady}, nil
	}
	now := server.tonightNow()
	if server.tonightShieldActive() {
		return PremeasureTonightResult{Status: PremeasureTonightWaitingForShield}, nil
	}
	if server.tonightRateLimited(now) {
		return PremeasureTonightResult{Status: PremeasureTonightRateLimited}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var work []premeasureTonightProfileWork
	airing, queued := 0, 0
	for _, a := range server.profiles {
		if a == nil || a.usenet == nil {
			continue
		}
		films := a.premeasureTonightFilms(ctx, now)
		if len(films) == 0 {
			continue
		}
		airing += len(films)
		pending := make([]premeasureFilm, 0, len(films))
		for _, film := range films {
			if a.usenet.premeasureReadyFilm(film, now) {
				continue
			}
			pending = append(pending, film)
		}
		if len(pending) > 0 {
			work = append(work, premeasureTonightProfileWork{a: a, films: pending})
			queued += len(pending)
		}
	}
	if airing == 0 {
		return PremeasureTonightResult{Status: PremeasureTonightNothing}, nil
	}
	if queued == 0 {
		return PremeasureTonightResult{Status: PremeasureTonightAlreadyReady}, nil
	}
	// Acquire every profile's gate before touching the rate limit, so a busy
	// nightly run answers ErrPremeasureBusy and never leaves half the family
	// queued.
	var acquired []*addon
	for _, item := range work {
		if !item.a.premeasureGate.TryLock() {
			for _, a := range acquired {
				a.premeasureGate.Unlock()
			}
			return PremeasureTonightResult{}, ErrPremeasureBusy
		}
		acquired = append(acquired, item.a)
	}
	server.premeasureTonightMu.Lock()
	if !server.premeasureTonightAt.IsZero() && now.Sub(server.premeasureTonightAt) < premeasureTonightCooldown {
		server.premeasureTonightMu.Unlock()
		for _, a := range acquired {
			a.premeasureGate.Unlock()
		}
		return PremeasureTonightResult{Status: PremeasureTonightRateLimited}, nil
	}
	server.premeasureTonightAt = now
	server.premeasureTonightMu.Unlock()
	workCtx := server.ctx
	if workCtx == nil {
		workCtx = context.Background()
	}
	for _, item := range work {
		go func(a *addon, films []premeasureFilm) {
			defer a.premeasureGate.Unlock()
			a.premeasureTonightRun(workCtx, films)
		}(item.a, item.films)
	}
	return PremeasureTonightResult{Status: PremeasureTonightQueued, Queued: queued}, nil
}

func (server *Server) tonightNow() time.Time {
	if server != nil && server.premeasureTonightClock != nil {
		return server.premeasureTonightClock()
	}
	return time.Now()
}

func (server *Server) tonightRateLimited(now time.Time) bool {
	server.premeasureTonightMu.Lock()
	defer server.premeasureTonightMu.Unlock()
	return !server.premeasureTonightAt.IsZero() && now.Sub(server.premeasureTonightAt) < premeasureTonightCooldown
}

func (server *Server) tonightShieldActive() bool {
	if server == nil {
		return false
	}
	if server.tracker != nil && server.PlaybackShield().Active {
		return true
	}
	for _, a := range server.profiles {
		if a != nil && a.playbackShieldActive() {
			return true
		}
	}
	return false
}

// premeasureTonightFilms lists the episodes that are new in Denmark today for
// the series on this profile's watchlist, in watchlist order.
func (a *addon) premeasureTonightFilms(ctx context.Context, now time.Time) []premeasureFilm {
	if a == nil || a.watchlist == nil || a.episodes == nil {
		return nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	saved, err := a.watchlist.ProfileTitles(queryCtx, a.profileID(), premeasureTonightSaved)
	if err != nil {
		logf("premeasure tonight: saved titles: %v", err)
		return nil
	}
	snapshot := a.currentSnapshot()
	today := now.In(copenhagen)
	seen := map[string]bool{}
	var films []premeasureFilm
	for _, title := range saved {
		if seen[title.IMDb] || !imdbIDPattern.MatchString(title.IMDb) {
			continue
		}
		item, inSnapshot := catalogSnapshotItem{}, false
		if snapshot != nil {
			item, inSnapshot = snapshot.Lookup(title.IMDb)
		}
		kind := title.Kind
		if kind == "" && inSnapshot {
			kind = item.Type
		}
		if kind != "series" {
			continue
		}
		show, ok := a.episodes.get(title.IMDb)
		if !ok {
			continue
		}
		aired := today
		if inSnapshot && item.Language != "" && !airsSameDay(item) {
			aired = today.AddDate(0, 0, -1) // the evening before, over there
		}
		episode := episodeAiringOn(show, aired.Format("2006-01-02"))
		if episode == nil {
			continue
		}
		t := target{Kind: "series", IMDb: title.IMDb, Season: episode.Season, Episode: episode.Episode}
		if !a.kidsAllowed(t) {
			continue
		}
		film := premeasureFilm{
			ID: title.IMDb, Kind: "series", Name: title.Title, Places: []string{"Til i aften"},
			Phase: phasePersonal, Personal: true, Season: episode.Season, Episode: episode.Episode,
		}
		if inSnapshot {
			if item.Name != "" {
				film.Name = item.Name
			}
			film.Language = item.Language
		}
		seen[title.IMDb] = true
		films = append(films, film)
	}
	return films
}

// episodeAiringOn returns the episode of the show whose air date is day
// (YYYY-MM-DD in Europe/Copenhagen), preferring the announced next episode.
func episodeAiringOn(show showSchedule, day string) *airedEpisode {
	for _, episode := range []*airedEpisode{show.Next, show.Last} {
		if episode != nil && episode.AirDate == day && episode.Season > 0 && episode.Episode > 0 {
			return episode
		}
	}
	return nil
}

// premeasureReadyFilm reports whether the title already has a ready upload
// (or a recent library check) so it does not need to be queued again. It uses
// the stored readiness rules outside the first-screen recheck window.
func (u *usenetService) premeasureReadyFilm(film premeasureFilm, now time.Time) bool {
	if u == nil {
		return false
	}
	probe := film
	probe.Phase = phaseHomeRows
	result, ok := u.premeasureShortcut(probe, now)
	return ok && coveredOutcome(result.Outcome)
}

// premeasureTonightRun runs the selected titles through the same premeasure
// worker path the night run uses (sequential search pacing, Playback Shield
// wait, indexer reserve, grabs and explore budget). It does not reset the
// explore budget, so it spends what is left.
func (a *addon) premeasureTonightRun(ctx context.Context, films []premeasureFilm) {
	u := a.usenet
	if u == nil || len(films) == 0 {
		return
	}
	if u.exploreLeft.Load() > 0 {
		if u.exploreGroups == nil {
			u.exploreGroups = a.loadExploreGroups(ctx)
		}
		u.exploreReliability = a.loadReliabilityRanks(ctx)
	}
	indexes := make([]int, len(films))
	for i := range films {
		indexes[i] = i
	}
	a.premeasureRun(ctx, films, indexes, time.Time{}, func(_ int, result premeasureResult) {
		logf("premeasure tonight: %s (%s): %s, %s", result.Name, result.IMDb, result.Outcome, result.Reason)
	})
}
