package stremio

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Run one attempt per eligible title in this round. The caller only
// revisits unfinished titles after all workers in the round have stopped.
func (a *addon) premeasureRound(ctx context.Context, films []premeasureFilm, indexes []int, until time.Time, previous map[int][]premeasureAttempt, done func(int, premeasureResult)) bool {
	startedAll := true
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
			startedAll = false
			break
		}
		if paused() {
			startedAll = false
			break
		}
		if earlier, ok := a.usenet.premeasureShortcut(films[i], a.scheduleNow()); ok && len(previous[i]) == 0 {
			done(i, earlier)
			continue
		}
		if !until.IsZero() && !a.usenet.waitForQueries(ctx, until, a.scheduleNow) {
			startedAll = false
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
					result.Outcome, result.Reason, result.Limited = premeasureMissing, premeasureShieldDeferredReason, true
					result.Attempts = previous[remaining]
					if len(result.Attempts) > 0 {
						a.usenet.recordSelection(films[remaining], nil, result)
					}
					done(remaining, result)
				}
			}
			startedAll = false
			break
		}
		if paused() {
			startedAll = false
			break
		}
		for int(active.Load()) >= premeasureParallelNow(a.scheduleNow()) {
			select {
			case <-ctx.Done():
				wg.Wait()
				return false
			case <-freed:
			case <-time.After(premeasureSlotPoll):
			}
		}
		if paused() {
			startedAll = false
			break
		}
		if !until.IsZero() && a.scheduleNow().After(until) {
			startedAll = false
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
				result = a.premeasureStep(ctx, films[i], false, previous[i], len(indexes) > 1, until)
			} else {
				result = a.premeasureOneMainUntil(ctx, films[i], false, until)
			}
			if ctx.Err() == nil {
				done(i, result)
			}
		}(i)
	}
	wg.Wait()
	return startedAll && ctx.Err() == nil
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
