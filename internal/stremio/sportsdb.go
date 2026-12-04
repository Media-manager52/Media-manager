package stremio

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"
)

// TheSportsDB's free key (123) answered 429 at one request every 2.1 s and
// a retry soon after extended the block, so every request from the UFC and
// boxing menus goes through one gate: at least 6 s apart, and after a 429
// a wait that doubles up to an hour.
const sportsDBInterval = 6 * time.Second

var errSportsDBRateLimited = errors.New("TheSportsDB rate limit")

type sportsDBGate struct {
	mu       sync.Mutex
	next     time.Time
	backoff  time.Duration
	interval time.Duration // tests shorten it
}

func (g *sportsDBGate) wait(ctx context.Context) error {
	g.mu.Lock()
	interval := g.interval
	if interval == 0 {
		interval = sportsDBInterval
	}
	now := time.Now()
	start := g.next
	if start.Before(now) {
		start = now
	}
	g.next = start.Add(interval)
	g.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(start)):
		return nil
	}
}

func (g *sportsDBGate) answered(limited bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !limited {
		g.backoff = 0
		return
	}
	g.backoff = min(max(2*g.backoff, time.Minute), time.Hour)
	if g.interval > 0 {
		g.backoff = g.interval
	}
	g.next = time.Now().Add(g.backoff)
	log.Printf("TheSportsDB rate limit, waiting %s", g.backoff)
}

type sportsDBEvent struct {
	ID          string `json:"idEvent"`
	Event       string `json:"strEvent"`
	League      string `json:"idLeague"`
	Date        string `json:"dateEvent"`
	LocalDate   string `json:"dateEventLocal"`
	Description string `json:"strDescriptionEN"`
	Venue       string `json:"strVenue"`
	City        string `json:"strCity"`
	Country     string `json:"strCountry"`
	Poster      string `json:"strPoster"`
	Fanart      string `json:"strFanart"`
	Thumb       string `json:"strThumb"`
	Postponed   string `json:"strPostponed"`
}

func (e sportsDBEvent) place() string {
	place := []string{}
	for _, part := range []string{e.Venue, e.City, e.Country} {
		if part = strings.TrimSpace(part); part != "" {
			place = append(place, part)
		}
	}
	return strings.Join(place, ", ")
}

type jsonGetter func(ctx context.Context, address string, out any) error

// eventsDay lists a league's events on a UTC date.
func (g *sportsDBGate) eventsDay(ctx context.Context, get jsonGetter, address, league, date string) ([]sportsDBEvent, error) {
	if err := g.wait(ctx); err != nil {
		return nil, err
	}
	var body struct {
		Events []sportsDBEvent `json:"events"`
	}
	err := get(ctx, address+"?"+url.Values{"d": {date}, "l": {league}}.Encode(), &body)
	limited := err != nil && strings.Contains(err.Error(), "answered 429")
	g.answered(limited)
	if limited {
		return nil, errSportsDBRateLimited
	}
	return body.Events, err
}
