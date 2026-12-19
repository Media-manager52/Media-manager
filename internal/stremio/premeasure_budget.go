package stremio

import (
	"encoding/json"
	"os"
	"time"
)

const (
	nightBudgetFile   = "night-budget.json"
	nightGrabLimit    = 2
	nightAttemptLimit = 4 // also bound work on free cache hits
	titleBudgetUsed   = "Udsat til næste nat, fordi titlens budget er brugt"
)

// A reservation precedes the provider request. A crash or an unreported
// cost counts conservatively. Only confirmed reuse releases a reservation.
// Profile state and the file are serialised by premeasured.writeMu.
type nightBudget struct {
	Day      string          `json:"day"`
	Grabs    map[string]int  `json:"grabs"`
	Explored map[string]bool `json:"explored"`
}

func (u *usenetService) saveNightBudget() bool {
	body, err := json.Marshal(u.premeasured.night)
	if err == nil {
		err = u.writePremeasureFileLocked(nightBudgetFile, body)
	}
	if err != nil {
		logf("premeasure: could not persist night budget: %v", err)
	}
	return err == nil
}

func (u *usenetService) reserveNight(t target, cached, explore bool) (func(premeasureAttempt), string) {
	done := func(premeasureAttempt) {}
	if cached && !explore {
		return done, ""
	}
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	b := &u.premeasured.night
	const unavailable = "Udsat, fordi nattens forbrug ikke kunne læses eller gemmes"
	if b.Day == "" {
		var saved nightBudget
		raw, err := os.ReadFile(u.premeasurePath(nightBudgetFile))
		if err == nil {
			if json.Unmarshal(raw, &saved) != nil || saved.Day == "" || saved.Grabs == nil || saved.Explored == nil {
				return nil, unavailable
			}
			*b = saved
		} else if !os.IsNotExist(err) {
			return nil, unavailable
		}
	}
	day := u.a.scheduleNow().In(copenhagen).Format(time.DateOnly)
	if b.Day != day {
		*b = nightBudget{day, map[string]int{}, map[string]bool{}}
	}
	key := premeasureCheckKey(t)
	if !cached && b.Grabs[key] >= nightGrabLimit {
		return nil, titleBudgetUsed
	}
	if explore {
		if b.Explored[key] || len(b.Explored) >= u.exploreAllowance() || !u.takeExplore() {
			return nil, "Udforskningens kvote er brugt. Prøver igen næste nat."
		}
		b.Explored[key] = true
	}
	if !cached {
		b.Grabs[key]++
	}
	if !u.saveNightBudget() {
		if !cached {
			b.Grabs[key]--
		}
		if explore {
			delete(b.Explored, key)
			u.exploreLeft.Add(1)
		}
		return nil, unavailable
	}
	return func(a premeasureAttempt) {
		if cached || a.Grab || a.UnknownCost {
			return
		}
		u.premeasured.writeMu.Lock()
		defer u.premeasured.writeMu.Unlock()
		if b.Day == day && b.Grabs[key] > 0 {
			b.Grabs[key]--
			u.saveNightBudget()
		}
	}, ""
}
