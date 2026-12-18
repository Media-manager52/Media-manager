package stremio

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// premeasureRun works on the films at the given indexes, a few at a time,
// and takes no new film after until (zero: no end). A film whose earlier
// outcome still holds is answered at once.
func (a *addon) premeasureRun(ctx context.Context, films []premeasureFilm, indexes []int, until time.Time, done func(int, premeasureResult)) {
	var wg sync.WaitGroup
	var active atomic.Int32
	freed := make(chan struct{}, 1)
	paused := func() bool {
		if !a.lanePaused(ctx, LanePremeasure) {
			return false
		}
		logf("premeasure: nattekørslen er sat på pause; stopper efter den igangværende film")
		return true
	}
	for pos, i := range indexes {
		if ctx.Err() != nil || !until.IsZero() && a.scheduleNow().After(until) {
			break
		}
		if paused() {
			break
		}
		if earlier, ok := a.usenet.premeasureShortcut(films[i], a.scheduleNow()); ok {
			done(i, earlier)
			continue
		}
		if !until.IsZero() && !a.usenet.waitForQueries(ctx, until, a.scheduleNow) {
			break
		}
		// Playback Shield: while anyone is streaming, nightly premeasure
		// (including its ffprobe preparation) pauses and resumes after the
		// last stream stops and the short grace period has passed.
		if !a.waitForPlaybackShield(ctx, until) {
			if ctx.Err() == nil && a.playbackShieldActive() {
				// The shield held the run until it was due again: the rest
				// of the titles wait for the next night and are recorded
				// separately from failures.
				for _, remaining := range indexes[pos:] {
					result := premeasureResultFor(films[remaining])
					result.Outcome, result.Reason = premeasureMissing, premeasureShieldDeferredReason
					done(remaining, result)
				}
			}
			break
		}
		if paused() {
			break
		}
		for int(active.Load()) >= premeasureParallelNow(a.scheduleNow()) {
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case <-freed:
			case <-time.After(premeasureSlotPoll):
			}
		}
		if paused() {
			break
		}
		if !until.IsZero() && a.scheduleNow().After(until) {
			break
		}
		active.Add(1)
		wg.Add(1)
		go func(i int) {
			defer func() {
				active.Add(-1)
				wg.Done()
				select {
				case freed <- struct{}{}:
				default:
				}
			}()
			var result premeasureResult
			if a.cfg.KidsMode {
				result = a.premeasureOne(ctx, films[i])
			} else {
				result = a.premeasureOneMain(ctx, films[i])
			}
			if ctx.Err() == nil {
				done(i, result)
			}
		}(i)
	}
	wg.Wait()
}

// summarizePremeasure fills a report's counts from its films.
func (u *usenetService) summarizePremeasure(report *premeasureReport, films []premeasureFilm) {
	report.Done, report.Covered, report.CoveredThisRun, report.Missing, report.Preparations = 0, 0, 0, 0, 0
	report.PreparationsByIndexer = map[string]int{}
	report.FirstScreen = premeasureCount{}
	report.Personal = premeasureCount{}
	firstScreen := map[string]bool{}
	for _, film := range films {
		if film.Phase == phaseFirstScreen || film.FirstScreen {
			report.FirstScreen.Films++
			firstScreen[film.ID] = true
		}
		if film.Phase == phasePersonal {
			report.Personal.Films++
		}
	}
	outcomes := map[string]string{}
	for _, result := range report.Films {
		if result.Reason == premeasureInterruptedBeforeReason {
			continue
		}
		report.Done++
		outcomes[result.IMDb] = result.Outcome
		switch {
		case result.Outcome == premeasureCovered:
			report.CoveredThisRun++
			report.Covered++
		case coveredOutcome(result.Outcome):
			report.Covered++
		default:
			report.Missing++
		}
		if firstScreen[result.IMDb] && coveredOutcome(result.Outcome) {
			report.FirstScreen.Covered++
		}
		if result.Phase == phasePersonal && coveredOutcome(result.Outcome) {
			report.Personal.Covered++
		}
		for _, attempt := range result.Attempts {
			report.Preparations++
			report.PreparationsByIndexer[attempt.Indexer]++
		}
	}
	report.MeasureSet = u.measureSetNow(outcomes)
	report.FirstLists = u.firstListsSince(time.Now().Add(-24 * time.Hour))
}

// target is what a run measures: the film, or the chosen episode of a
// series (its first when no episode was chosen).
func (film premeasureFilm) target() target {
	if film.Kind == "series" {
		season, episode := film.Season, film.Episode
		if season < 1 {
			season = 1
		}
		if episode < 1 {
			episode = 1
		}
		return target{Kind: "series", IMDb: film.ID, Season: season, Episode: episode}
	}
	return target{Kind: "movie", IMDb: film.ID}
}
