package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *addon) boxingEnabled() bool { return !a.cfg.KidsMode && a.boxing.url != "" }

func (c *boxingCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *boxingCache) loadLocked() {
	if c.days != nil {
		return
	}
	c.days = map[string]boxingDay{}
	if c.path == "" {
		return
	}
	if raw, err := os.ReadFile(c.path); err == nil && json.Unmarshal(raw, &c.days) != nil {
		c.days = map[string]boxingDay{}
	}
}

// snapshotLocked deep-copies the cached days so the caller can encode and
// write them after c.mu is released. Fights are copied because the
// availability checker updates them in place.
func (c *boxingCache) snapshotLocked() map[string]boxingDay {
	days := make(map[string]boxingDay, len(c.days))
	for date, day := range c.days {
		copied := day
		if day.Fights != nil {
			copied.Fights = append([]boxingFight(nil), day.Fights...)
		}
		days[date] = copied
	}
	return days
}

func (c *boxingCache) queueSnapshotLocked() (uint64, map[string]boxingDay) {
	c.daysVersion++
	return c.daysVersion, c.snapshotLocked()
}

// writeDays writes a captured snapshot outside c.mu in version order, so an
// older snapshot can never overwrite a newer one.
func (c *boxingCache) writeDays(version uint64, days map[string]boxingDay) {
	if version == 0 || c.path == "" {
		return
	}
	path := c.path
	save := func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return writeJSONState(path, days, 0o600)
	}
	if err := c.dayWriter.write(version, save); err != nil {
		logf("boxing snapshot failed: %v", err)
		c.dayRetrier.schedule(version, func() error { return c.dayWriter.write(version, save) })
	}
}

// pendingLocked is the newest day still to fetch, or "".
func (c *boxingCache) pendingLocked(now time.Time) string {
	today := now.UTC()
	for i := 0; i < boxingDays; i++ {
		date := today.AddDate(0, 0, -i).Format("2006-01-02")
		day, ok := c.days[date]
		if !ok || (i < boxingRecentDays && now.Sub(day.Fetched) > boxingRecentRefresh) {
			return date
		}
	}
	return ""
}

// ensure starts the background fetcher and availability checker once.
func (c *boxingCache) ensure() {
	c.start.Do(func() {
		c.mu.Lock()
		c.loadLocked()
		c.nudged = make(chan struct{}, 1)
		c.mu.Unlock()
		go c.fetch()
		if c.check != nil && c.owner != nil {
			go c.owner.checkBoxingAvailability()
		}
	})
}

func (c *boxingCache) fetch() {
	for {
		c.mu.Lock()
		date := c.pendingLocked(c.clock())
		c.mu.Unlock()
		if date == "" {
			select {
			case <-c.nudged:
			case <-time.After(time.Hour):
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
		events, err := c.gate.eventsDay(ctx, c.get, c.url, boxingLeagueID, date)
		cancel()
		if errors.Is(err, errSportsDBRateLimited) {
			continue // the gate waits before the next request
		}
		if err != nil {
			logf("boxing %s: %v", date, err)
			time.Sleep(time.Minute)
			continue
		}
		fights := []boxingFight{}
		for _, event := range events {
			name := strings.Join(strings.Fields(event.Event), " ")
			if (event.League != "" && event.League != boxingLeagueID) || !boxingFightName.MatchString(name) ||
				strings.EqualFold(event.Postponed, "yes") || event.ID == "" || len(event.ID) > 10 {
				continue
			}
			local := firstNonEmpty(event.LocalDate, event.Date, date)
			if _, err := time.Parse("2006-01-02", local); err != nil {
				local = date
			}
			fights = append(fights, boxingFight{ID: event.ID, Date: local, Name: name, Poster: firstNonEmpty(event.Poster, event.Thumb),
				Background: firstNonEmpty(event.Fanart, event.Thumb), Description: strings.TrimSpace(event.Description), Venue: event.place()})
		}
		c.mu.Lock()
		for i := range fights {
			for _, old := range c.days[date].Fights {
				if old.ID == fights[i].ID {
					fights[i].Streams, fights[i].Checked = old.Streams, old.Checked
				}
			}
		}
		c.days[date] = boxingDay{Fights: fights, Fetched: c.clock()}
		version, snapshot := c.queueSnapshotLocked()
		c.mu.Unlock()
		c.writeDays(version, snapshot)
	}
}
