package stremio

import (
	"context"
	"sync"
	"time"
)

// premeasurePass is one run. It checks personal titles and the whole first
// screen, then takes further films until the next run is due.
func (a *addon) premeasurePass(ctx context.Context, until time.Time) {
	a.premeasureGate.Lock()
	defer a.premeasureGate.Unlock()
	if a.lanePaused(ctx, LanePremeasure) {
		logf("premeasure: nattekørslen er sat på pause; springer kørslen over")
		return
	}
	u := a.usenet
	u.refreshLearning(ctx, true)
	u.exploreLeft.Store(int32(u.exploreAllowance()))
	u.exploreGroups = a.loadExploreGroups(ctx)
	u.exploreReliability = a.loadReliabilityRanks(ctx)
	a.loadContinuePages(ctx)
	films := a.premeasureFilms()
	report := premeasureReport{Started: a.scheduleNow().UTC(), Running: true, Catalog: a.cfg.PremeasureCatalog, Rows: a.premeasureRows(),
		Depth: a.cfg.PremeasureDepth, Total: len(films), PreparationsByIndexer: map[string]int{}}
	var first, priority, rest, measureSet []int
	for i, film := range films {
		if film.Phase == phaseFirstScreen || film.FirstScreen {
			measureSet = append(measureSet, i)
		}
		switch {
		case film.Personal || film.Phase == phasePersonal:
			priority = append(priority, i)
		case film.Phase == phaseFirstScreen:
			first = append(first, i)
		default:
			rest = append(rest, i)
		}
	}
	u.prioritizeDemand(films, first, a.scheduleNow())
	u.prioritizeDemand(films, rest, a.scheduleNow())
	priority = append(priority, first...)
	logf("premeasure: run started: %d films, %d personal, %d on the first screen", len(films), len(priority)-len(first), len(measureSet))
	// The first run's first screen becomes the measure set.
	u.startMeasureSet(films, measureSet)
	results := make([]premeasureResult, len(films))
	var mu, saving sync.Mutex
	save := func(final bool) {
		saving.Lock()
		defer saving.Unlock()
		interruptedReason := premeasureInterruptedBeforeReason
		if final && a.lanePaused(ctx, LanePremeasure) {
			interruptedReason = "Nattekørslen er sat på pause"
		}
		mu.Lock()
		snapshot := report
		snapshot.Films = nil
		for i, result := range results {
			if result.Outcome == "" {
				if !final {
					continue
				}
				result = premeasureResultFor(films[i])
				result.Outcome, result.Reason = premeasureMissing, interruptedReason
			}
			snapshot.Films = append(snapshot.Films, result)
		}
		mu.Unlock()
		u.summarizePremeasure(&snapshot, films)
		snapshot.Running = !final
		if final && ctx.Err() == nil {
			snapshot.Finished = a.scheduleNow().UTC()
		}
		if err := u.savePremeasureReport(snapshot, final); err != nil {
			logf("premeasure: could not save the report: %v", err)
		}
		if final {
			what := "a ready upload"
			if a.cfg.KidsMode {
				what = "a ready upload with Danish speech"
			}
			logf("premeasure: run ended: %d of %d films have %s (%d covered in this run), first screen %d of %d, %d preparations",
				snapshot.Covered, snapshot.Total, what, snapshot.CoveredThisRun, snapshot.FirstScreen.Covered, snapshot.FirstScreen.Films, snapshot.Preparations)
		}
	}
	finished := 0
	done := func(i int, result premeasureResult) {
		mu.Lock()
		results[i] = result
		finished++
		count := finished
		mu.Unlock()
		if (films[i].Phase == phaseFirstScreen || films[i].FirstScreen) && result.Checked.IsZero() {
			u.rememberMeasureBefore(result)
		}
		if len(result.Attempts) > 0 || premeasurePriorityPhase(result.Phase) {
			logf("premeasure: %s (%s): %s, %s", result.Name, result.IMDb, result.Outcome, result.Reason)
		}
		if count%20 == 0 {
			save(false)
		}
	}
	a.premeasureRun(ctx, films, priority, time.Time{}, done)
	if ctx.Err() == nil {
		save(false)
		a.premeasureRun(ctx, films, rest, until, done)
	}
	save(true)
}
