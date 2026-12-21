package stremio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// The night job's memory of uploads that could not be used for one title.
//
// Release health (usenet_health.go) hides a failed release from viewers for
// two hours, which is long over the next night, so the same upload used to
// take one of a title's few grabs night after night. This memory is only
// read by pre-measuring: a viewer can still pick the release.
const (
	nightFailuresFile  = "failures.json"
	nightFailureSkip   = 7 * 24 * time.Hour
	nightFailureForget = 14 * 24 * time.Hour
)

// How many nights an upload may fail before it is skipped for a week.
const (
	nightsForFinal     = 1 // it cannot work: articles gone, no such episode
	nightsForFailed    = 2 // AltMount could not open it
	nightsForUncertain = 3 // the indexer did not deliver it, or it was never measured
)

type nightFailure struct {
	Release string    `json:"release"`
	Reason  string    `json:"reason"`
	Day     string    `json:"day"` // the last night counted
	Nights  int       `json:"nights"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until,omitzero"`
}

func nightFailureKey(t target, healthKey string) string {
	return premeasureCheckKey(t) + " " + healthKey
}

// nightsBeforeSkip says how many nights this preparation error is worth, or 0
// when it says nothing about the upload (an outage, a timeout, a pause).
func nightsBeforeSkip(err error) int {
	var failure *prepareFailure
	known := errors.As(err, &failure)
	switch {
	case errors.Is(err, errDeadRelease), known && failure.episodeMissing:
		return nightsForFinal
	case known && failure.countable:
		return nightsForFailed
	case known && failure.safe:
		return nightsForUncertain
	case blockablePrepareError(err):
		return nightsForFailed
	}
	return 0
}

// noteNightFailure counts a failed attempt once per night. It reports true
// the night the upload starts being skipped.
func (u *usenetService) noteNightFailure(t target, info choiceInfo, reason string, limit int) bool {
	if limit < 1 || info.healthKey == "" {
		return false
	}
	now := u.a.scheduleNow()
	day := now.In(copenhagen).Format(time.DateOnly)
	key := nightFailureKey(t, info.healthKey)
	u.premeasured.mu.Lock()
	entry := u.premeasured.failures[key]
	if !entry.Until.IsZero() && !now.Before(entry.Until) {
		// Its week is over: it starts again.
		entry = nightFailure{}
	}
	skippedBefore := !entry.Until.IsZero()
	if entry.Day != day {
		entry.Nights++
	}
	entry.Release, entry.Reason, entry.Day, entry.At = info.title, reason, day, now.UTC()
	if entry.Nights >= limit && !skippedBefore {
		entry.Until = now.UTC().Add(nightFailureSkip)
	}
	if u.premeasured.failures == nil {
		u.premeasured.failures = map[string]nightFailure{}
	}
	u.premeasured.failures[key] = entry
	for old, failure := range u.premeasured.failures {
		if now.Sub(failure.At) > nightFailureForget {
			delete(u.premeasured.failures, old)
		}
	}
	u.premeasured.mu.Unlock()
	u.saveNightFailures()
	return !skippedBefore && !entry.Until.IsZero()
}

// noteNightError remembers a failed preparation. An upload AltMount could not
// open on two nights is also taken off this title's list for viewers for a
// week, like three failures within one day are: at one attempt a night that
// limit was never reached.
func (a *addon) noteNightError(t target, info choiceInfo, reason string, err error) {
	if a.usenet.noteNightFailure(t, info, reason, nightsBeforeSkip(err)) && countablePrepareFailure(err) {
		if hideFailedRelease(a.failures, t, info.title, "Klargøringen mislykkedes flere nætter", time.Now().UTC()) {
			a.invalidateRelease(info.title)
		}
	}
}

// noteNightOutcome remembers how a preparation that went well ended.
func (u *usenetService) noteNightOutcome(t target, info choiceInfo, result string) {
	switch result {
	case attemptNotReady, attemptNotMeasured:
		u.noteNightFailure(t, info, result, nightsForUncertain)
	default:
		u.clearNightFailure(t, info.healthKey)
	}
}

// clearNightFailure forgets an upload that worked.
func (u *usenetService) clearNightFailure(t target, healthKey string) {
	key := nightFailureKey(t, healthKey)
	u.premeasured.mu.Lock()
	_, known := u.premeasured.failures[key]
	delete(u.premeasured.failures, key)
	u.premeasured.mu.Unlock()
	if known {
		u.saveNightFailures()
	}
}

// clearNightFailures forgets everything about one title, so the owner's own
// retry really tries it all again.
func (u *usenetService) clearNightFailures(t target) {
	prefix := nightFailureKey(t, "")
	removed := false
	u.premeasured.mu.Lock()
	for key := range u.premeasured.failures {
		if strings.HasPrefix(key, prefix) {
			delete(u.premeasured.failures, key)
			removed = true
		}
	}
	u.premeasured.mu.Unlock()
	if removed {
		u.saveNightFailures()
	}
}

// nightSkips is the release health keys skipped for t tonight.
func (u *usenetService) nightSkips(t target) map[string]bool {
	prefix := nightFailureKey(t, "")
	now := u.a.scheduleNow()
	var skipped map[string]bool
	u.premeasured.mu.Lock()
	defer u.premeasured.mu.Unlock()
	for key, failure := range u.premeasured.failures {
		if health, found := strings.CutPrefix(key, prefix); found && now.Before(failure.Until) {
			if skipped == nil {
				skipped = map[string]bool{}
			}
			skipped[health] = true
		}
	}
	return skipped
}

// skippedPromising counts the listed uploads that promise Danish speech but
// are skipped after failing on earlier nights.
func (u *usenetService) skippedPromising(t target, entries []streamEntry, danishOriginal bool) int {
	skipped := u.nightSkips(t)
	count := 0
	for _, entry := range entries {
		if skipped[releaseHealthKey(entry.release)] && (playableDanish(entry.release) || premeasureTier(entry.release, danishOriginal) > 0) {
			count++
		}
	}
	return count
}

func nightSkippedReason(count int) string {
	if count == 1 {
		return "1 lovende udgave fejlede de seneste nætter og springes over i op til en uge"
	}
	return fmt.Sprintf("%d lovende udgaver fejlede de seneste nætter og springes over i op til en uge", count)
}

func (u *usenetService) saveNightFailures() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.Marshal(u.premeasured.failures)
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked(nightFailuresFile, body)
	}
	if err != nil {
		logf("premeasure: could not save the failed uploads: %v", err)
	}
}

func (u *usenetService) loadNightFailures() map[string]nightFailure {
	failures := map[string]nightFailure{}
	raw, err := os.ReadFile(u.premeasurePath(nightFailuresFile))
	if err == nil && json.Unmarshal(raw, &failures) != nil {
		logf("premeasure: could not read the failed uploads")
		return map[string]nightFailure{}
	}
	return failures
}
