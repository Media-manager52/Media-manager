package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// artworkFor returns the cached artwork of a card and whether it was looked
// up; a card not looked up yet is queued for the background fetcher.
func (c *ufcCache) artworkFor(event ufcEvent) (ufcArtwork, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	art, ok := c.artwork[event.Date]
	if ok && time.Now().Before(art.Until) {
		return art, true
	}
	if c.queued == nil {
		c.queued = map[string]bool{}
		c.queue = make(chan ufcEvent, 512)
	}
	if !c.queued[event.Date] {
		select {
		case c.queue <- event:
			c.queued[event.Date] = true
		default:
		}
	}
	c.start.Do(func() { go c.fetchArtwork() })
	return art, ok // an expired entry still serves until it is refreshed
}

// loadLocked reads the saved artwork once, so a restart does not ask
// TheSportsDB for every card again.
func (c *ufcCache) loadLocked() {
	if c.artwork != nil {
		return
	}
	c.artwork = map[string]ufcArtwork{}
	if c.path == "" {
		return
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return
	}
	if json.Unmarshal(raw, &c.artwork) != nil {
		c.artwork = map[string]ufcArtwork{}
	}
}

func (c *ufcCache) store(date string, art ufcArtwork) {
	c.mu.Lock()
	c.loadLocked()
	c.artwork[date] = art
	if c.path == "" {
		c.mu.Unlock()
		return
	}
	// Copy the map under the lock; JSON encoding and the file write happen
	// after the lock is released, in version order.
	snapshot := make(map[string]ufcArtwork, len(c.artwork))
	for event, entry := range c.artwork {
		snapshot[event] = entry
	}
	c.artVersion++
	version, path := c.artVersion, c.path
	c.mu.Unlock()
	save := func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return writeJSONState(path, snapshot, 0o600)
	}
	if err := c.artWriter.write(version, save); err != nil {
		logf("UFC artwork snapshot failed: %v", err)
		c.artRetrier.schedule(version, func() error { return c.artWriter.write(version, save) })
	}
}

// artworkNow looks a card up at once unless its artwork is cached.
func (c *ufcCache) artworkNow(ctx context.Context, event ufcEvent) {
	c.mu.Lock()
	c.loadLocked()
	art, ok := c.artwork[event.Date]
	c.mu.Unlock()
	if ok && time.Now().Before(art.Until) {
		return
	}
	art, err := c.lookupArtwork(ctx, event)
	if err != nil {
		logf("ufc artwork %s: %v", event.Date, err)
		return
	}
	c.store(event.Date, art)
}

// fetchArtwork asks TheSportsDB for queued cards one at a time through the
// shared rate gate; a card that hit the limit is queued again.
func (c *ufcCache) fetchArtwork() {
	for event := range c.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
		art, err := c.lookupArtwork(ctx, event)
		cancel()
		if errors.Is(err, errSportsDBRateLimited) {
			select {
			case c.queue <- event: // still queued; try again after the wait
				continue
			default:
			}
		}
		c.mu.Lock()
		delete(c.queued, event.Date)
		c.mu.Unlock()
		if err != nil {
			logf("ufc artwork %s: %v", event.Date, err)
		} else {
			c.store(event.Date, art)
		}
	}
}

// lookupArtwork asks for the card's date and, when TheSportsDB has nothing
// there, the next and the previous day: it files cards by UTC date, so an
// American evening card is often on the following day.
func (c *ufcCache) lookupArtwork(ctx context.Context, event ufcEvent) (ufcArtwork, error) {
	ttl := ufcArtworkTTL
	day, err := time.Parse("2006-01-02", event.Date)
	if err != nil {
		return ufcArtwork{}, err
	}
	if time.Since(day) < ufcRecentDays*24*time.Hour {
		ttl = 24 * time.Hour
	}
	if c.artworkURL == "" {
		return ufcArtwork{Until: time.Now().Add(ttl)}, nil
	}
	for _, offset := range []int{0, 1, -1} {
		art, found, err := c.lookupArtworkOn(ctx, event, day.AddDate(0, 0, offset).Format("2006-01-02"))
		if err != nil {
			return ufcArtwork{}, err
		}
		if found {
			art.Until = time.Now().Add(ttl)
			return art, nil
		}
	}
	// Not on TheSportsDB (yet): the fallback poster stands in until then.
	return ufcArtwork{Until: time.Now().Add(min(ttl, 7*24*time.Hour))}, nil
}

func (c *ufcCache) lookupArtworkOn(ctx context.Context, event ufcEvent, date string) (ufcArtwork, bool, error) {
	events, err := c.gate.eventsDay(ctx, c.getJSON, c.artworkURL, ufcLeagueID, date)
	if err != nil {
		return ufcArtwork{}, false, err
	}
	body := struct{ Events []sportsDBEvent }{events}
	best, bestScore := -1, -1
	for i, found := range body.Events {
		if found.League != "" && found.League != ufcLeagueID {
			continue
		}
		if score := ufcNameOverlap(event.Name, found.Event); score > bestScore {
			best, bestScore = i, score
		}
	}
	// Another day's card is only accepted when it names the same fighters
	// or the same card number.
	if best < 0 || (date != event.Date && bestScore == 0) {
		return ufcArtwork{}, false, nil
	}
	found := body.Events[best]
	art := ufcArtwork{Event: strings.TrimSpace(found.Event), Poster: firstNonEmpty(found.Poster, found.Thumb),
		Background: firstNonEmpty(found.Fanart, found.Thumb), Description: strings.TrimSpace(found.Description)}
	place := []string{}
	for _, part := range []string{found.Venue, found.City, found.Country} {
		if part = strings.TrimSpace(part); part != "" {
			place = append(place, part)
		}
	}
	art.Venue = strings.Join(place, ", ")
	return art, true, nil
}

var ufcNameWord = regexp.MustCompile(`[\p{L}0-9]+`)

// ufcNameOverlap counts the words two card names share beyond "UFC",
// "Fight", "Night" and "vs".
func ufcNameOverlap(a, b string) int {
	words := map[string]bool{}
	for _, word := range ufcNameWord.FindAllString(strings.ToLower(a), -1) {
		words[word] = true
	}
	shared := 0
	for _, word := range ufcNameWord.FindAllString(strings.ToLower(b), -1) {
		switch word {
		case "ufc", "fight", "night", "vs", "on", "espn", "abc", "fox":
			continue
		}
		if words[word] {
			shared++
			delete(words, word)
		}
	}
	return shared
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
