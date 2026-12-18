package stremio

import (
	"strings"
	"time"
)

// copenhagen is the owner's calendar: "I dag" means today in Denmark.
var copenhagen = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Copenhagen"); err == nil {
		return loc
	}
	return time.Local
}()

func (s *episodeSchedule) today() time.Time {
	now := s.now().In(copenhagen)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

func parseAirDate(value string) (time.Time, bool) {
	day, err := time.Parse("2006-01-02", value)
	return day, err == nil
}

// due reports whether a show should be asked about again: never checked
// first, failed ones after an hour, running ones daily, the rest weekly.
func (s *episodeSchedule) due(show showSchedule, known bool) bool {
	if !known || show.CheckedAt.IsZero() {
		return true
	}
	age := s.now().Sub(show.CheckedAt)
	if show.Error != "" {
		return age >= episodeFailedRetry
	}
	if show.Next != nil {
		if day, ok := parseAirDate(show.Next.AirDate); ok && !day.After(s.today()) {
			return age >= episodeAiredStale
		}
	}
	if show.active(s.today()) {
		return age >= episodeActiveStale
	}
	return age >= episodeIdleStale
}

func (show showSchedule) active(today time.Time) bool {
	switch show.Status {
	case "Returning Series", "In Production", "Planned", "Pilot":
		return true
	}
	if show.Next != nil {
		return true
	}
	if show.Last != nil {
		if day, ok := parseAirDate(show.Last.AirDate); ok && today.Sub(day) <= episodeActiveWindow {
			return true
		}
	}
	return false
}

// latest is the newest aired episode: the next one counts once its day has
// passed, so a show stays right between two daily checks. A Danish (Nordic)
// show's episode counts on its air date: it is out in Denmark that day (the
// julekalendere on 1 December). An American air date is US evening, so it
// is out in Denmark the day after.
func (show showSchedule) latest(today time.Time, sameDay bool) *airedEpisode {
	if show.Next != nil {
		if day, ok := parseAirDate(show.Next.AirDate); ok && (day.Before(today) || sameDay && day.Equal(today)) {
			return show.Next
		}
	}
	if show.Last != nil {
		if day, ok := parseAirDate(show.Last.AirDate); ok && !day.After(today) {
			return show.Last
		}
	}
	return nil
}

// upcoming is the next announced episode with a real date from today on;
// for a Danish show from tomorrow on, since today's is already out.
func (show showSchedule) upcoming(today time.Time, sameDay bool) *airedEpisode {
	if show.Next == nil {
		return nil
	}
	if day, ok := parseAirDate(show.Next.AirDate); ok && day.After(today) || ok && !sameDay && day.Equal(today) {
		return show.Next
	}
	return nil
}

// airsSameDay: Nordic shows are out in Denmark on their air date.
func airsSameDay(item catalogSnapshotItem) bool {
	return nordicLanguages[strings.ToLower(strings.TrimSpace(item.Language))]
}
