package stremio

import (
	"context"
	"errors"
	"strings"
	"time"
)

// premeasureOne covers one film, or says why it could not. Outside the first
// screen a film covered or checked recently is not searched again.
func (a *addon) premeasureOne(ctx context.Context, film premeasureFilm) premeasureResult {
	return a.premeasureOneWith(ctx, film, false)
}

// premeasureOneWith is premeasureOne; force ignores a recent checked outcome so
// the owner's single-title retry really measures the title again.
func (a *addon) premeasureOneWith(ctx context.Context, film premeasureFilm, force bool) premeasureResult {
	return a.premeasureStep(ctx, film, force, nil, false, time.Time{})
}

func (a *addon) premeasureStep(ctx context.Context, film premeasureFilm, force bool, prior []premeasureAttempt, yield bool, until time.Time) (result premeasureResult) {
	u := a.usenet
	t := film.target()
	ctx = context.WithValue(ctx, backgroundSearch{}, true)
	u.refreshReserve(ctx)
	result = premeasureResultFor(film)
	result.Attempts = prior
	var considered []streamEntry
	defer func() {
		if result.Outcome != premeasurePending {
			u.recordSelection(film, considered, result)
		}
	}()
	if !u.measures.start(t) {
		result.Outcome, result.Limited, result.Reason = premeasureMissing, true, "Titlen er allerede ved at blive målt"
		return result
	}
	defer u.measures.finish(t)
	if force && len(prior) == 0 {
		u.clearNightFailures(t)
	}
	if !force && len(prior) == 0 {
		if earlier, ok := u.premeasureShortcut(film, time.Now()); ok {
			return earlier
		}
	}
	defer func() {
		if result.Outcome == premeasurePending || ctx.Err() != nil {
			return
		}
		// A slow or refused preparation or measurement says nothing about
		// the film: it is checked again tomorrow, not in a week.
		for _, attempt := range result.Attempts {
			if attempt.Result == attemptNotMeasured || attempt.Result == attemptNotReady || strings.HasPrefix(attempt.Result, attemptFailedPrefix) {
				result.Limited = true
			}
		}
		u.rememberChecked(result)
	}()
	// The next list for the film is built from what tonight found.
	defer a.dropStreams(t)
	if len(prior) == 0 && a.libraryHasDanishSpeech(ctx, t) {
		result.Outcome, result.Reason = premeasureLibrary, "Biblioteksfil med dansk tale"
		return result
	}
	danishOriginal := strings.EqualFold(film.Language, "da")
	tried := map[string]bool{}
	rejected := 0
	explored, explorePaused := false, false
	for _, attempt := range prior {
		tried[normalizeReleaseTitle(attempt.Release)] = true
		explored = explored || attempt.Explored
	}
	u.refreshLearning(ctx, true)
	for {
		if yield && len(result.Attempts) > len(prior) && !explored {
			last := result.Attempts[len(result.Attempts)-1]
			if last.Result != attemptDanish && last.Result != attemptPreparedAgain {
				result.Outcome = premeasurePending
				return result
			}
		}
		if ctx.Err() != nil {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		entries, err := u.premeasureSearch(ctx, t)
		if considered == nil {
			considered = entries
		}
		if err != nil {
			result.Outcome, result.Reason, result.Limited = premeasureMissing, "Søgningen hos indexerne fejlede", true
			return result
		}
		key := t.Kind + ":" + t.stremioID()
		result.Limited = u.wasLimited(key) || u.wasIncomplete(key)
		if entry, ok := u.readyDanishEntry(t, entries); ok {
			result.Outcome, result.Reason = premeasureReady, "Der var allerede en klar udgave med målt dansk tale"
			if len(result.Attempts) > 0 {
				result.Outcome, result.Reason = premeasureCovered, "Udgave med målt dansk tale klargjort i nat"
			}
			result.Release = entry.release.Title
			u.rememberPremeasured(t, entry.release.Title)
			return result
		}
		next, ok := u.pickPremeasureCandidate(t, entries, tried, danishOriginal)
		if ok && len(result.Attempts) >= nightAttemptLimit {
			result.Outcome, result.Limited, result.Reason = premeasureMissing, true, titleBudgetUsed
			return result
		}
		if !ok && !explored && !result.Limited && (len(result.Attempts) == 0 ||
			len(result.Attempts) == 1 && result.Attempts[0].Result == attemptNoDanish) && !u.pickCandidate(t, entries, tried, danishOriginal, false) {
			// No usable hint remains. Explore once, including after a false hint, among the uploads
			// that most often have it anyway, within tonight's budget.
			// Exploring is the most speculative background measurement, so it
			// waits for the Playback Shield before spending any budget.
			if a.lanePaused(ctx, LaneExplore) {
				explorePaused = true
				logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
			} else if u.exploreLeft.Load() <= 0 {
				if _, found := u.pickExploreCandidate(t, entries, tried); found {
					result.Outcome, result.Limited = premeasureMissing, true
					result.Reason = premeasureMissingReason(entries, result.Attempts, 0) + ". Udforskningens kvote er brugt. Prøver igen næste nat."
					return result
				}
			} else {
				if !a.waitForPlaybackShield(ctx, until) {
					result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
					return result
				}
				if a.lanePaused(ctx, LaneExplore) {
					explorePaused = true
					logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
				} else if candidate, found := u.pickExploreCandidate(t, entries, tried); found {
					next, ok, explored = candidate, true, true
				}
			}
		}
		if !ok && u.pickCandidate(t, entries, tried, danishOriginal, false) {
			// The promising uploads are on indexers whose grabs are kept
			// for viewers today.
			result.Outcome, result.Limited = premeasureMissing, true
			result.Reason = "De lovende udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
			return result
		}
		if !ok {
			result.Outcome = premeasureMissing
			skipped := 0
			if explorePaused {
				result.Limited = true
				result.Reason = "Udforskning er sat på pause"
			} else {
				result.Reason = premeasureMissingReason(entries, result.Attempts, u.readyUnmeasured(t, entries, danishOriginal))
				if skipped = u.skippedPromising(t, entries, danishOriginal); skipped > 0 {
					if len(result.Attempts) == 0 {
						result.Reason = nightSkippedReason(skipped)
					} else {
						result.Reason += ". " + nightSkippedReason(skipped)
					}
				}
			}
			if result.Limited && !explorePaused {
				result.Reason += " (en indexer svarede ikke, var langsom eller havde nået sin grænse, eller en klargøring fejlede; prøves igen i morgen)"
			}
			if skipped > 0 {
				// A new upload may work tomorrow: do not rest the title a week.
				result.Limited = true
			}
			return result
		}
		if !explored && !a.waitForPlaybackShield(ctx, until) {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		info := u.choice(next.id)
		attempt := premeasureAttempt{Release: info.title, Indexer: info.indexer, Explored: explored, Comparison: next.comparison}
		if !info.measured {
			attempt.Forecast = &info.forecast
		}
		settleGrab := u.reserveGrab(info)
		if settleGrab == nil {
			// Down to the viewers' reserve since it was chosen: the next
			// choice takes another indexer's copy, or the film comes back
			// tomorrow. The name is not marked tried.
			result.Limited = true
			if rejected++; rejected < 3 {
				continue
			}
			result.Outcome = premeasureMissing
			result.Reason = "De lovende udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
			return result
		}
		settle, refusal := u.reserveNight(t, info.cached, explored)
		if refusal != "" {
			settleGrab(nil)
			result.Outcome, result.Limited, result.Reason = premeasureMissing, true, refusal
			if explored {
				result.Reason = premeasureMissingReason(entries, result.Attempts, 0) + ". " + refusal
			}
			return result
		}
		tried[normalizeReleaseTitle(next.entry.release.Title)] = true
		work, meter := meteredPreparation(ctx, info.cached)
		var raw string
		if next.remeasure {
			// Ready but never measured (Media Manager's measuring was busy):
			// asking Media Manager to prepare it again measures it; the
			// file and the NZB are usually reused.
			if raw, err = u.prepareUpstream(work, next.id); err == nil {
				u.rememberReady(info, raw)
			}
		} else {
			raw, err = u.premeasurePrepare(work, next.id)
		}
		meter.record(&attempt)
		if errors.Is(err, errBackgroundDeferred) || errors.Is(err, context.Canceled) {
			attempt.aborted = true
		}
		settleGrab(meter)
		settle(attempt)
		if err != nil {
			attempt.Result = attemptFailedPrefix + err.Error()
			if !attempt.aborted {
				u.noteNightError(t, info, attempt.Result, err)
			}
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		u.waitOnMount(ctx, raw)
		if next.again {
			// A new copy of the NZB is measured again before its card
			// says Danish speech for the new file.
			attempt.Result = attemptPreparedAgain
			if !u.waitReadyDanish(ctx, t) {
				attempt.Result = attemptNotReady
			}
			if ctx.Err() == nil {
				u.noteNightOutcome(t, info, attempt.Result)
			}
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		measured, ok := u.waitMeasured(ctx, t, next.id, info, raw)
		switch {
		case !ok:
			attempt.Result = attemptNotMeasured
		case measured.Unreadable:
			attempt.Result = attemptUnreadable
		case measuredDanishAudio(measured) && needsDolbyVision(measured):
			attempt.Result = attemptDanishDV
		case measuredDanishAudio(measured):
			attempt.Result = attemptDanish
		case measured.value("program_audio") == "unknown" || len(measured.values("audio_languages")) == 0:
			attempt.Result = attemptUnknownSpeech
		default:
			attempt.Result = attemptNoDanish
		}
		if ok {
			attempt.Audio = measured.values("audio_languages")
		}
		if ctx.Err() == nil {
			u.noteNightOutcome(t, info, attempt.Result)
		}
		result.Attempts = append(result.Attempts, attempt)
	}
}
