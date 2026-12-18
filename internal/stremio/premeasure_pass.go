package stremio

import (
	"strconv"
	"time"
)

// A pre-measuring run goes through the titles in this order:
//
//  0. personal titles: everything on a viewer's Min liste and the next
//     episode of a series someone watched in the last 14 days;
//  1. the first screen of the home rows (the first STREMIO_KIDS_PREMEASURE_
//     DEPTH films of each row in STREMIO_KIDS_PREMEASURE_ROWS), each film once;
//  2. the rest of those rows;
//  3. with STREMIO_KIDS_PREMEASURE_SCOPE=catalog, every other film of the
//     catalog, row by row (teen rows last).
//
// The first screen is checked in full every run (unless it was checked and
// covered in the last 12 hours, so a restart does not search it all again).
// The rest is skipped while it is covered (its file is on the mount) or was
// checked within a week (a day when an indexer was at its limit, slow, or a
// preparation failed). A run starts when the addon starts and then every day
// at STREMIO_KIDS_PREMEASURE_AT; a run still going at that time stops taking
// new films, so the next run checks the first screen again and then goes on
// where the catalog was left. It works on two films at a time at night
// (22-07) and one during the day, so a viewer's own preparation is never
// queued behind many of them.
//
// The films of the first run's first screen are the measure set: every report
// says how many of them had a ready Danish upload before pre-measuring touched
// them and how many have one now, and the first-list records say whether a
// child's first list of such a film had one.

const premeasureSlotPoll = 2 * time.Second

// Phases of a run.
const (
	phaseFirstScreen = 0
	phaseHomeRows    = 1
	phaseCatalog     = 2
	// phasePersonal is run before all row phases, but keeps its own
	// number so older reports and the first-screen measure set keep their
	// meaning.
	phasePersonal = 3
)

func premeasurePriorityPhase(phase int) bool {
	return phase == phasePersonal || phase == phaseFirstScreen
}

// premeasureFilm is one title in the order of a run. A generic series is
// measured at its first episode; a personal continuation names its next one.
type premeasureFilm struct {
	ID       string
	Kind     string // "movie" (default) or "series"
	Name     string
	Language string
	Places   []string // "row #position"
	Phase    int
	// Season and Episode name the exact episode of a personal series; 0/0
	// means the series' first episode, as for the generic rows.
	Season   int
	Episode  int
	Personal bool
	// FirstScreen also marks a personal title that is on one of the home
	// rows' first screens, so that coverage still counts every such title.
	FirstScreen bool
}

// premeasureParallelNow is how many films are worked on at once.
func premeasureParallelNow(now time.Time) int {
	if hour := now.In(copenhagen).Hour(); hour >= 22 || hour < 7 {
		return 2
	}
	return 1
}

// nextPremeasure is the next time of day at (HH:MM, Copenhagen) after now.
func nextPremeasure(now time.Time, at string) time.Time {
	loc := copenhagen
	local := now.In(loc)
	hour, _ := strconv.Atoi(at[:2])
	minute, _ := strconv.Atoi(at[3:])
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(local) {
		next = time.Date(local.Year(), local.Month(), local.Day()+1, hour, minute, 0, 0, loc)
	}
	return next
}
