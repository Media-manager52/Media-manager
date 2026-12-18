package stremio

import (
	"strings"
	"time"
)

// premeasureNightEndsAt is the hour (Danish time) when the coming night is
// over: a run before it is the coming night ("i nat"), not the next day.
const premeasureNightEndsAt = 6

// PremeasureDay says which day the owner should expect the next night run.
// The website turns these codes into "i nat", "i dag" and "i morgen".
type PremeasureDay string

const (
	// PremeasureTonight is the coming night: a run before 06:00 that is less
	// than a day away.
	PremeasureTonight PremeasureDay = "tonight"
	// PremeasureToday is later on the same Danish day.
	PremeasureToday PremeasureDay = "today"
	// PremeasureTomorrow is tomorrow, after the coming night.
	PremeasureTomorrow PremeasureDay = "tomorrow"
)

// PremeasureRunInput is what the next-run answer needs from the last night
// run: when it finished, whether one is running, and how many titles it left
// for the next one.
type PremeasureRunInput struct {
	Finished time.Time
	Running  bool
	// Counted is true once a night run has counted the catalog; without it
	// Waiting and WaitingPersonal are unknown and stay out of the answer.
	Counted         bool
	Waiting         int
	WaitingPersonal int
}

// PremeasureSchedule answers the owner's practical question about the night
// run: when the next one happens and how much is queued for it. It only reads:
// it never moves the schedule and never starts a run.
type PremeasureSchedule struct {
	// At is the next run in Danish time (Europe/Copenhagen).
	At   time.Time     `json:"at"`
	Time string        `json:"time"`
	Day  PremeasureDay `json:"day"`
	// Waiting is how many titles the next run still has to find a ready
	// Danish upload for, and WaitingPersonal how many of those are on Min
	// liste or in a series someone is watching.
	Waiting         *int `json:"waiting,omitempty"`
	WaitingPersonal *int `json:"waiting_personal,omitempty"`
	// DeferredByShield is true while the Playback Shield holds a run that is
	// already due because viewers are streaming, and DeferredStreams is how
	// many are watching.
	DeferredByShield bool `json:"deferred_by_shield"`
	DeferredStreams  int  `json:"deferred_streams,omitempty"`
}

// NextPremeasureSchedule describes the next night run of a profile whose
// configured time is at (HH:MM Danish time). now is the current moment; the
// answer never points at a time in the past.
func NextPremeasureSchedule(now time.Time, at string, run PremeasureRunInput, shield PlaybackShieldStatus) *PremeasureSchedule {
	at = strings.TrimSpace(at)
	if !premeasureClock.MatchString(at) {
		return nil
	}
	danish := now.In(copenhagen)
	when := nextPremeasure(danish, at)
	if when.IsZero() {
		return nil
	}
	when = when.In(copenhagen)
	if !when.After(danish) {
		// The configured minute is the current one; the next run is the one
		// after it, never a time that has already passed.
		when = when.AddDate(0, 0, 1)
	}
	schedule := &PremeasureSchedule{At: when, Time: when.Format("15:04"), Day: premeasureDayOf(danish, when)}
	if run.Counted {
		waiting, personal := run.Waiting, run.WaitingPersonal
		if waiting < 0 {
			waiting = 0
		}
		if personal < 0 {
			personal = 0
		}
		if personal > waiting {
			personal = waiting
		}
		schedule.Waiting, schedule.WaitingPersonal = &waiting, &personal
	}
	// The occurrence a day earlier than the next one has passed without a run
	// finishing, no run is in flight and someone is streaming: the Playback
	// Shield is holding it.
	if !run.Running && shield.Enabled && shield.LiveStreams > 0 {
		if due := when.AddDate(0, 0, -1); !danish.Before(due) && due.After(run.Finished) {
			schedule.DeferredByShield, schedule.DeferredStreams = true, shield.LiveStreams
		}
	}
	return schedule
}

// premeasureDayOf says whether when (Danish time) is the coming night, later
// today or tomorrow, counted from now.
func premeasureDayOf(now, when time.Time) PremeasureDay {
	if when.Format("2006-01-02") == now.Format("2006-01-02") {
		if when.Hour() < premeasureNightEndsAt {
			return PremeasureTonight
		}
		return PremeasureToday
	}
	if when.Hour() < premeasureNightEndsAt {
		return PremeasureTonight
	}
	return PremeasureTomorrow
}
