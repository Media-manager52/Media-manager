package stremio

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ufcEvents returns every UFC card Wikipedia lists, newest first, cached.
func (a *addon) ufcEvents(ctx context.Context) ([]ufcEvent, error) {
	c := &a.ufc
	c.build.Lock()
	defer c.build.Unlock()
	c.mu.Lock()
	events, until := c.events, c.eventsUntil
	c.mu.Unlock()
	if len(events) > 0 && time.Now().Before(until) {
		return events, nil
	}
	address := c.eventsURL
	if address == "" {
		return nil, errors.New("the UFC event list is not configured")
	}
	var body struct {
		Parse struct {
			Wikitext string `json:"wikitext"`
		} `json:"parse"`
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	err := c.getJSON(work, address, &body)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	parsed := parseUFCEvents(body.Parse.Wikitext)
	if err == nil && len(parsed) == 0 {
		err = errors.New("the UFC event list had no cards")
	}
	ttl := ufcRowTTL
	if err != nil {
		ttl = ufcErrorTTL
		parsed = events // keep the last good list through an outage
	}
	c.mu.Lock()
	c.events, c.eventsUntil = parsed, time.Now().Add(ttl)
	c.mu.Unlock()
	if len(parsed) == 0 {
		return nil, err
	}
	return parsed, nil
}

// parseUFCEvents reads the "Scheduled events" and "Past events" tables of
// Wikipedia's List of UFC events. Each row has the card's link and a
// {{dts|2026|Nov|21}} date.
func parseUFCEvents(wikitext string) []ufcEvent {
	seen := map[string]bool{}
	events := []ufcEvent{}
	for _, section := range []string{"==Scheduled events==", "==Past events=="} {
		start := strings.Index(wikitext, section)
		if start < 0 {
			continue
		}
		table := wikitext[start:]
		if end := strings.Index(table, "\n|}"); end >= 0 {
			table = table[:end]
		}
		for _, row := range strings.Split(table, "\n|-")[1:] {
			event, ok := parseUFCRow(row)
			if !ok || seen[event.Date] {
				// Two cards on one day last happened in 2014; keep the first.
				continue
			}
			seen[event.Date] = true
			events = append(events, event)
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Date > events[j].Date })
	return events
}

func parseUFCRow(row string) (ufcEvent, bool) {
	date := ufcWikiDate.FindStringSubmatch(row)
	if date == nil {
		return ufcEvent{}, false
	}
	day, err := parseWikiDate(date[1], date[2], date[3])
	if err != nil {
		return ufcEvent{}, false
	}
	for _, line := range strings.Split(row, "\n") {
		if !strings.HasPrefix(line, "|") || ufcWikiDate.MatchString(line) {
			continue
		}
		name := ""
		if link := ufcWikiLink.FindStringSubmatch(line); link != nil {
			name = link[1]
			if link[2] != "" {
				name = link[2]
			}
		} else {
			name = strings.TrimPrefix(ufcWikiMarkup.ReplaceAllString(line, ""), "|")
		}
		name = strings.Join(strings.Fields(strings.ReplaceAll(name, "&nbsp;", " ")), " ")
		if strings.HasPrefix(strings.ToUpper(name), "UFC") && len(name) <= 120 {
			return ufcEvent{Date: day, Name: name}, true
		}
	}
	return ufcEvent{}, false
}

func parseWikiDate(year, month, day string) (string, error) {
	for _, layout := range []string{"2006 Jan 2", "2006 January 2", "2006 1 2"} {
		if parsed, err := time.Parse(layout, year+" "+month+" "+day); err == nil {
			return parsed.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("unknown date %s %s %s", year, month, day)
}

// ufcEventByID finds a card by its ufc:<date> id.
func (a *addon) ufcEventByID(ctx context.Context, id string) (ufcEvent, bool) {
	if !ufcIDPattern.MatchString(id) {
		return ufcEvent{}, false
	}
	events, _ := a.ufcEvents(ctx)
	for _, event := range events {
		if event.id() == id {
			return event, true
		}
	}
	return ufcEvent{}, false
}

// ufcAiredToday is the US Eastern date: cards air in the American evening.
func ufcAiredToday(now time.Time) string {
	if eastern, err := time.LoadLocation("America/New_York"); err == nil {
		return now.In(eastern).Format("2006-01-02")
	}
	return now.UTC().Format("2006-01-02")
}
