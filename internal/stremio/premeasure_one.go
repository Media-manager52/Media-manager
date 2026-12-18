package stremio

import (
	"context"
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
func (a *addon) premeasureOneWith(ctx context.Context, film premeasureFilm, force bool) (result premeasureResult) {
	u := a.usenet
	t := film.target()
	ctx = context.WithValue(ctx, backgroundSearch{}, true)
	u.refreshReserve(ctx)
	result = premeasureResultFor(film)
	if !force {
		if earlier, ok := u.premeasureShortcut(film, time.Now()); ok {
			return earlier
		}
	}
	defer func() {
		if ctx.Err() != nil {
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
	if a.libraryHasDanishSpeech(ctx, t) {
		result.Outcome, result.Reason = premeasureLibrary, "Biblioteksfil med dansk tale"
		return result
	}
	danishOriginal := strings.EqualFold(film.Language, "da")
	tried := map[string]bool{}
	rejected := 0
	explored, explorePaused := false, false
	for {
		if ctx.Err() != nil {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		entries, err := u.premeasureSearch(ctx, t)
		if err != nil {
			result.Outcome, result.Reason, result.Limited = premeasureMissing, "Søgningen hos indexerne fejlede", true
			return result
		}
		key := t.Kind + ":" + t.stremioID()
		result.Limited = u.wasLimited(key) || u.wasIncomplete(key)
		if entry, ok := u.readyDanishEntry(t, entries); ok {
			result.Outcome, result.Reason = premeasureReady, "Der var allerede en klar udgave med målt dansk tale"
			if len(result.Attempts) > 0 {
				result.Outcome, result.Reason = premeasureCovered, "Udgave med dansk tale målt og klargjort i nat"
			}
			result.Release = entry.release.Title
			u.rememberPremeasured(t, entry.release.Title)
			return result
		}
		next, ok := u.pickPremeasureCandidate(t, entries, tried, danishOriginal)
		if !ok && !explored && len(result.Attempts) == 0 {
			// No upload hints at Danish speech: measure one of the uploads
			// that most often have it anyway, within tonight's budget.
			// Exploring is the most speculative background measurement, so it
			// waits for the Playback Shield before spending any budget.
			if a.lanePaused(ctx, LaneExplore) {
				explorePaused = true
				logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
			} else {
				if !a.waitForPlaybackShield(ctx, time.Time{}) {
					result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
					return result
				}
				if a.lanePaused(ctx, LaneExplore) {
					explorePaused = true
					logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
				} else if candidate, found := u.pickExploreCandidate(t, entries, tried); found && u.takeExplore() {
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
			if explorePaused {
				result.Reason = "Udforskning er sat på pause"
			} else {
				result.Reason = premeasureMissingReason(entries, result.Attempts, u.readyUnmeasured(t, entries, danishOriginal))
			}
			if result.Limited {
				result.Reason += " (en indexer svarede ikke, var langsom eller havde nået sin grænse, eller en klargøring fejlede; prøves igen i morgen)"
			}
			return result
		}
		info := u.choice(next.id)
		attempt := premeasureAttempt{Release: next.entry.release.Title, Indexer: info.indexer, Explored: explored}
		if !u.takeGrab(info.indexer) {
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
		tried[normalizeReleaseTitle(next.entry.release.Title)] = true
		var raw string
		if next.remeasure {
			// Ready but never measured (Media Manager's measuring was busy):
			// asking Media Manager to prepare it again measures it; the
			// file and the NZB are usually reused.
			if !a.waitForPlaybackShield(ctx, time.Time{}) {
				result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
				return result
			}
			if raw, err = u.prepareUpstream(ctx, next.id); err == nil {
				u.rememberReady(info, raw)
			}
		} else {
			raw, err = u.premeasurePrepare(ctx, next.id)
		}
		if err != nil {
			attempt.Result = attemptFailedPrefix + err.Error()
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
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		measured, ok := u.waitMeasured(ctx, t, next.entry.release.Title)
		switch {
		case !ok:
			attempt.Result = attemptNotMeasured
		case hasDanishAudio(measured) && needsDolbyVision(measured):
			attempt.Result = attemptDanishDV
		case hasDanishAudio(measured):
			attempt.Result = attemptDanish
		default:
			attempt.Result = attemptNoDanish
		}
		if ok {
			attempt.Audio = measured.values("audio_languages")
		}
		result.Attempts = append(result.Attempts, attempt)
	}
}
