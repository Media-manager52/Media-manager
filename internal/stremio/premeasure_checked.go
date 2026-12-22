package stremio

import (
	"encoding/json"
	"time"
)

// premeasureCheck is a film's last checked outcome.
type premeasureCheck struct {
	At      time.Time `json:"at"`
	Outcome string    `json:"outcome"`
	Reason  string    `json:"reason"`
	Release string    `json:"release,omitempty"`
	Limited bool      `json:"limited,omitempty"`
}

// premeasureShortcut is an earlier outcome that still holds: outside the
// first screen a film still covered (its file is on the mount), a library
// file checked within a week, or a film missing and checked within a week (a
// day when an indexer was at its limit or something failed). On the first
// screen only a covered film checked in the last 12 hours, so a restart does
// not search the whole first screen again.
func (u *usenetService) premeasureShortcut(film premeasureFilm, now time.Time) (premeasureResult, bool) {
	result := premeasureResultFor(film)
	u.premeasured.mu.Lock()
	covered, isCovered := u.premeasured.films[film.ID]
	if isCovered && !covered.matchesTarget(film.target()) {
		isCovered = false
	}
	check, isChecked := u.premeasured.checked[premeasureCheckKey(film.target())]
	u.premeasured.mu.Unlock()
	age := now.Sub(check.At)
	if premeasurePriorityPhase(film.Phase) && (!isChecked || age >= premeasureFirstScreenRecheck || !coveredOutcome(check.Outcome)) {
		return result, false
	}
	// Recheck older children’s records once. Those could be based on a provider fallback.
	if isCovered && (!u.a.cfg.KidsMode || covered.VerifiedSpeech) && !releaseBannedFor(film.target(), covered.Release) && !releaseFailedFor(film.target(), covered.Release) {
		if raw := u.readyPathFor(film.target(), usenetRelease{Title: covered.Release}); raw != "" && raw == covered.Path && u.validPrepared(raw) {
			reason := "Klar udgave fra en tidligere kørsel"
			if u.a.cfg.KidsMode {
				reason = "Klar dansk udgave fra en tidligere kørsel"
			}
			result.Outcome, result.Reason, result.Release, result.Checked = premeasureReady, reason, covered.Release, covered.CoveredAt
			return result, true
		}
	}
	if !isChecked {
		return result, false
	}
	switch {
	case check.Outcome == premeasureLibrary && age < premeasureRecheck:
	case check.Outcome == premeasureMissing && (age < premeasureRecheckLimited || !check.Limited && age < premeasureRecheck):
	default:
		return result, false
	}
	result.Outcome, result.Reason, result.Limited, result.Checked = check.Outcome, check.Reason, check.Limited, check.At
	return result, true
}

// rememberChecked keeps a film's outcome for the next runs.
func (u *usenetService) rememberChecked(result premeasureResult) {
	u.premeasured.mu.Lock()
	if u.premeasured.checked == nil {
		u.premeasured.checked = map[string]premeasureCheck{}
	}
	u.premeasured.checked[premeasureResultKey(result)] = premeasureCheck{At: time.Now().UTC(), Outcome: result.Outcome, Reason: result.Reason, Release: result.Release, Limited: result.Limited}
	u.pruneCheckedLocked(time.Now())
	u.premeasured.mu.Unlock()
	u.saveChecked()
}

// pruneCheckedLocked forgets the outcomes too old to hold (premeasureShortcut),
// so the file does not grow with every episode ever checked. The measure set's
// films stay: measureSetNow counts them. The caller holds premeasured.mu.
func (u *usenetService) pruneCheckedLocked(now time.Time) {
	measured := map[string]bool{}
	if u.premeasured.measure != nil {
		for _, imdb := range u.premeasured.measure.Films {
			measured[imdb] = true
		}
	}
	for key, check := range u.premeasured.checked {
		if now.Sub(check.At) > premeasureRecheck && !measured[key] {
			delete(u.premeasured.checked, key)
		}
	}
}

func (u *usenetService) saveChecked() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.Marshal(u.premeasured.checked)
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("checked.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the checked films: %v", err)
	}
}
