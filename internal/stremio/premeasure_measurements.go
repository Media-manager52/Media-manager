package stremio

import (
	"encoding/json"
	"slices"
	"time"
)

// premeasureMeasureSet is the first run's first screen: the films the
// improvement is measured on. Before says, per film, whether it had a ready
// Danish choice the first time pre-measuring looked at it, before it did
// anything for it.
type premeasureMeasureSet struct {
	Since  time.Time       `json:"since"`
	Films  []string        `json:"films"`
	Before map[string]bool `json:"before"`
}

// startMeasureSet makes the first run's first screen the measure set.
func (u *usenetService) startMeasureSet(films []premeasureFilm, first []int) {
	u.premeasured.mu.Lock()
	if u.premeasured.measure != nil || len(first) == 0 {
		u.premeasured.mu.Unlock()
		return
	}
	set := &premeasureMeasureSet{Since: time.Now().UTC(), Before: map[string]bool{}}
	for _, i := range first {
		set.Films = append(set.Films, films[i].ID)
	}
	u.premeasured.measure = set
	u.premeasured.mu.Unlock()
	u.saveMeasureSet()
}

// rememberMeasureBefore notes a measure-set film's state the first time
// pre-measuring checked it; a run cut short keeps the films it reached.
func (u *usenetService) rememberMeasureBefore(result premeasureResult) {
	u.premeasured.mu.Lock()
	set := u.premeasured.measure
	if set == nil || !slices.Contains(set.Films, result.IMDb) {
		u.premeasured.mu.Unlock()
		return
	}
	if _, known := set.Before[result.IMDb]; known {
		u.premeasured.mu.Unlock()
		return
	}
	if set.Before == nil {
		set.Before = map[string]bool{}
	}
	set.Before[result.IMDb] = result.Outcome == premeasureLibrary || result.Outcome == premeasureReady
	u.premeasured.mu.Unlock()
	u.saveMeasureSet()
}

func (u *usenetService) saveMeasureSet() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.MarshalIndent(u.premeasured.measure, "", "  ")
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("measure-set.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the measure set: %v", err)
	}
}

// measureSetNow counts the measure set's films with a ready Danish choice:
// this run's outcome when it has one, else a library file or a covered upload
// still on the mount.
func (u *usenetService) measureSetNow(outcomes map[string]string) premeasureMeasure {
	u.premeasured.mu.Lock()
	set := u.premeasured.measure
	if set == nil {
		u.premeasured.mu.Unlock()
		return premeasureMeasure{}
	}
	result := premeasureMeasure{Since: set.Since, Films: len(set.Films)}
	for _, before := range set.Before {
		if before {
			result.CoveredBefore++
		}
	}
	type earlier struct {
		outcome string
		film    premeasuredFilm
		covered bool
	}
	rest := map[string]earlier{}
	for _, id := range set.Films {
		if outcome, ok := outcomes[id]; ok {
			if coveredOutcome(outcome) {
				result.CoveredNow++
			}
			continue
		}
		film, covered := u.premeasured.films[id]
		rest[id] = earlier{outcome: u.premeasured.checked[id].Outcome, film: film, covered: covered}
	}
	u.premeasured.mu.Unlock()
	for _, film := range rest {
		if film.outcome == premeasureLibrary || film.covered && u.validPrepared(film.film.Path) {
			result.CoveredNow++
		}
	}
	return result
}

func (u *usenetService) inMeasureSet(imdb string) bool {
	u.premeasured.mu.Lock()
	defer u.premeasured.mu.Unlock()
	if u.premeasured.measure == nil {
		return false
	}
	for _, id := range u.premeasured.measure.Films {
		if id == imdb {
			return true
		}
	}
	return false
}
