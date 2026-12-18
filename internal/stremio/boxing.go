package stremio

import (
	"context"
	"regexp"
	"sync"
	"time"
)

// The Boxing tile. Boxing has no single event list like UFC's, so the fights
// come from TheSportsDB's boxing league day by day: the last four months are
// fetched once in the background (one request per day, through the shared
// rate gate) and saved; the last few days are asked again while results and
// artwork arrive. Each fight has the id boxing:<TheSportsDB event id>; Media
// Manager searches it by both fighters and the date (event_id boxing:<date>).

const (
	boxingIDPrefix       = "boxing:"
	boxingLeagueID       = "4445"
	boxingDays           = 120
	boxingRecentDays     = 3 // asked again: late uploads of results and artwork
	boxingRecentRefresh  = 12 * time.Hour
	boxingRowLimit       = 80
	boxingFallbackPoster = "https://r2.thesportsdb.com/images/media/league/poster/wow5br1784784356.jpg"
)

var (
	boxingIDPattern = regexp.MustCompile(`^boxing:[0-9]{1,10}$`)
	boxingFightName = regexp.MustCompile(`(?i)\S\s+vs\.?\s+\S`)
)

type boxingFight struct {
	ID          string `json:"id"`
	Date        string `json:"date"` // the local date of the fight
	Name        string `json:"name"`
	Poster      string `json:"poster,omitempty"`
	Background  string `json:"background,omitempty"`
	Description string `json:"description,omitempty"`
	Venue       string `json:"venue,omitempty"`
	// Streams is how many uploads Media Manager found when it was last
	// asked (Checked); a fight nobody uploaded is left out of the row.
	Streams int       `json:"streams,omitempty"`
	Checked time.Time `json:"checked,omitempty"`
}

func (f boxingFight) id() string { return boxingIDPrefix + f.ID }

type boxingDay struct {
	Fights  []boxingFight `json:"fights"`
	Fetched time.Time     `json:"fetched"`
}

type boxingCache struct {
	mu          sync.Mutex
	days        map[string]boxingDay // by UTC date, as TheSportsDB files them
	daysVersion uint64
	dayWriter   orderedFileWriter
	dayRetrier  snapshotRetrier
	start       sync.Once
	path        string
	gate        *sportsDBGate
	get         jsonGetter
	url         string // TheSportsDB eventsday
	now         func() time.Time
	nudged      chan struct{}
	// check asks Media Manager how many uploads a fight has; nil leaves
	// every fight listed.
	check         func(ctx context.Context, fight boxingFight) (int, error)
	checkInterval time.Duration
	owner         *addon
}

const (
	boxingCheckInterval = 30 * time.Second // between availability checks
	boxingNewFight      = 14 * 24 * time.Hour
)

// needsCheck: a fight not checked yet, or one without uploads again after
// 12 hours while it is new (uploads come late) and weekly after that.
func (c *boxingCache) needsCheck(fight boxingFight, now time.Time) bool {
	if c.check == nil || fight.Streams > 0 {
		return false
	}
	if fight.Checked.IsZero() {
		return true
	}
	day, err := time.Parse("2006-01-02", fight.Date)
	if err == nil && now.Sub(day) < boxingNewFight {
		return now.Sub(fight.Checked) > boxingRecentRefresh
	}
	return now.Sub(fight.Checked) > 7*24*time.Hour
}

// checkAvailability asks Media Manager about one fight at a time, newest
// first, so the row shows only fights that can be played.
func (a *addon) checkBoxingAvailability() {
	c := &a.boxing
	interval := c.checkInterval
	if interval == 0 {
		interval = boxingCheckInterval
	}
	for {
		fights, _ := a.boxingFights()
		now := c.clock()
		today := now.UTC().Format("2006-01-02")
		var next *boxingFight
		for i := range fights {
			if fights[i].Date <= today && c.needsCheck(fights[i], now) {
				next = &fights[i]
				break
			}
		}
		if next == nil {
			time.Sleep(min(30*time.Minute, 1000*interval))
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		streams, err := c.check(ctx, *next)
		cancel()
		if err != nil {
			logf("boxing availability %s: %v", next.ID, err)
		}
		// Always record Checked even on error so a permanently invalid or
		// failing fight never head-of-line blocks older fights forever.
		c.mu.Lock()
		for date, day := range c.days {
			for i := range day.Fights {
				if day.Fights[i].ID == next.ID {
					if err == nil {
						day.Fights[i].Streams = streams
					}
					day.Fights[i].Checked = now
				}
			}
			c.days[date] = day
		}
		version, snapshot := c.queueSnapshotLocked()
		c.mu.Unlock()
		c.writeDays(version, snapshot)
		time.Sleep(interval)
	}
}
