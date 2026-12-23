package stremio

import (
	"context"
	"strings"
	"time"
)

const mainPremeasureMaxAttempts = 2

// premeasureOneMain covers one adult-profile home title (movie or series
// S01E01) so the top recommended card starts immediately when a viewer opens
// it. Unlike the kids profile, it does not require Danish speech: a library
// copy or any ready, healthy release that plays on every TV already covers the
// title.
func (a *addon) premeasureOneMain(ctx context.Context, film premeasureFilm) premeasureResult {
	return a.premeasureOneMainWith(ctx, film, false)
}

// premeasureOneMainWith is premeasureOneMain; force ignores a recent checked
// outcome for the owner's single-title retry.
func (a *addon) premeasureOneMainWith(ctx context.Context, film premeasureFilm, force bool) premeasureResult {
	return a.premeasureOneMainUntil(ctx, film, force, time.Time{})
}

func (a *addon) premeasureOneMainUntil(ctx context.Context, film premeasureFilm, force bool, until time.Time) (result premeasureResult) {
	u := a.usenet
	t := film.target()
	ctx = context.WithValue(ctx, backgroundSearch{}, true)
	u.refreshReserve(ctx)
	result = premeasureResultFor(film)
	if !u.measures.start(t) {
		result.Outcome, result.Limited, result.Reason = premeasureMissing, true, "Titlen er allerede ved at blive målt"
		return result
	}
	defer u.measures.finish(t)

	if force {
		u.clearNightFailures(t)
	} else {
		if earlier, ok := u.premeasureShortcut(film, time.Now()); ok {
			return earlier
		}
	}
	defer func() {
		if ctx.Err() != nil {
			return
		}
		for _, attempt := range result.Attempts {
			if attempt.Result == attemptNotReady || strings.HasPrefix(attempt.Result, attemptFailedPrefix) {
				result.Limited = true
			}
		}
		u.rememberChecked(result)
	}()
	defer a.dropStreams(t)
	if status, err := a.status(ctx, t); err == nil && len(status.Files) > 0 {
		result.Outcome, result.Reason = premeasureLibrary, "Allerede i biblioteket"
		return result
	}
	u.refreshLearning(ctx, true)
	entries, err := u.premeasureSearch(ctx, t)
	defer func() { u.recordSelection(film, entries, result) }()
	if err != nil {
		result.Outcome, result.Reason, result.Limited = premeasureMissing, "Søgningen hos indexerne fejlede", true
		return result
	}
	key := t.Kind + ":" + t.stremioID()
	result.Limited = u.wasLimited(key) || u.wasIncomplete(key)
	if entry, ok := u.readyMainEntry(t, entries); ok {
		result.Outcome, result.Reason = premeasureReady, "Der var allerede en klar udgave"
		result.Release = entry.release.Title
		u.rememberPremeasured(t, entry.release.Title)
		return result
	}
	tried := map[string]bool{}
	rejected := 0
	for len(result.Attempts) < mainPremeasureMaxAttempts {
		if ctx.Err() != nil {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		next, ok := u.pickMainPremeasureCandidate(t, entries, tried, true)
		if !ok {
			if _, any := u.pickMainPremeasureCandidate(t, entries, tried, false); any {
				result.Outcome, result.Limited = premeasureMissing, true
				result.Reason = "De bedste udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
				return result
			}
			result.Outcome = premeasureMissing
			if len(result.Attempts) > 0 {
				result.Reason = "Klargøringen af topkandidaterne fejlede"
			} else {
				result.Reason = "Ingen egnet Usenet-udgivelse fundet"
				if skipped := len(u.nightSkips(t)); skipped > 0 {
					// A new upload may work tomorrow: do not rest the title a week.
					result.Limited, result.Reason = true, nightSkippedReason(skipped)
				}
			}
			return result
		}
		if !a.waitForPlaybackShield(ctx, until) {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		info := u.choice(next.id)
		attempt := premeasureAttempt{Release: info.title, Indexer: info.indexer}
		if !info.measured {
			attempt.Forecast = &info.forecast
		}
		settleGrab := u.reserveGrab(info)
		if settleGrab == nil {
			result.Limited = true
			if rejected++; rejected < 3 {
				continue
			}
			result.Outcome = premeasureMissing
			result.Reason = "De bedste udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
			return result
		}
		tried[normalizeReleaseTitle(next.entry.release.Title)] = true
		work, meter := meteredPreparation(ctx, info.cached)
		raw, prepErr := u.premeasurePrepare(work, next.id)
		meter.record(&attempt)
		settleGrab(meter)
		if prepErr != nil {
			attempt.Result = attemptFailedPrefix + prepErr.Error()
			u.noteNightError(t, info, attempt.Result, prepErr)
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		u.waitOnMount(ctx, raw)
		if !u.validPrepared(raw) {
			attempt.Result = attemptNotReady
			if ctx.Err() == nil {
				u.noteNightOutcome(t, info, attempt.Result)
			}
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		u.clearNightFailure(t, info.healthKey)
		attempt.Result = "Klargjort"
		result.Attempts = append(result.Attempts, attempt)
		result.Outcome = premeasureCovered
		result.Reason = "Udgave klargjort i nat"
		result.Release = next.entry.release.Title
		u.rememberPremeasured(t, next.entry.release.Title)
		return result
	}
	result.Outcome = premeasureMissing
	result.Limited = true
	result.Reason = "Klargøringen af topkandidaterne fejlede"
	return result
}

func (u *usenetService) readyMainEntry(t target, entries []streamEntry) (streamEntry, bool) {
	for _, entry := range entries {
		if entry.release.Unreadable || entry.release.lastResort == lastResortStereo || cinemaCopy(entry.release.Title) || needsDolbyVision(entry.release) || fightPart(entry.release.Title) > 1 {
			continue
		}
		if u.onMount(t, entry, true) {
			return entry, true
		}
	}
	return streamEntry{}, false
}

func (u *usenetService) pickMainPremeasureCandidate(t target, entries []streamEntry, tried map[string]bool, reserve bool) (premeasureCandidate, bool) {
	eligible := make([]streamEntry, 0, len(entries))
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		r := entry.release
		if releaseBannedFor(t, r.Title) || releaseFailedFor(t, r.Title) || tried[normalizeReleaseTitle(r.Title)] || cinemaCopy(r.Title) || entry.release.lastResort == lastResortStereo || isPackEntry(entry) || fightPart(r.Title) > 1 || needsDolbyVision(r) || u.onMount(t, entry, false) {
			continue
		}
		id, ok := u.measurableCopy(t, r, reserve)
		if !ok {
			continue
		}
		eligible = append(eligible, entry)
		ids = append(ids, id)
	}
	if len(eligible) == 0 {
		return premeasureCandidate{}, false
	}
	pick := recommendedKind(eligible, t.Kind == "series")
	// Preserve the usual recommendation when the expected playability
	// and retrieval cost are similar.
	for i, id := range ids {
		a, b := u.listedChoice(id), u.listedChoice(ids[pick])
		if a.cached && !b.cached || a.cached == b.cached && a.forecast.priority(false) > b.forecast.priority(false)+1 {
			pick = i
		}
	}
	return premeasureCandidate{entry: eligible[pick], id: ids[pick]}, true
}
