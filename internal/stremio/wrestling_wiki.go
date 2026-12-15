package stremio

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Wrestling events from Wikipedia. TMDB has most WWE and AEW events but
// names many without the promotion ("WrestleMania 42", "Royal Rumble
// 2026"), lists them twice or late, so the rows missed WrestleMania, the
// Royal Rumble and the Saturday Night's Main Events. Wikipedia's event lists
// are complete and current; TMDB now only adds artwork and a description.
// Each event has its own id, <wwe|nxt|aew>:<date>; Media Manager searches it
// by name and year and keeps uploads dated that day (event_id).

var (
	wrestlingIDPattern  = regexp.MustCompile(`^(wwe|nxt|aew):([0-9]{4}-[0-9]{2}-[0-9]{2})(?:-[2-9])?$`)
	wikiMonthDay        = regexp.MustCompile(`^(January|February|March|April|May|June|July|August|September|October|November|December) ([0-9]{1,2})$`)
	wikiTableYear       = regexp.MustCompile(`id="?Past_events_([0-9]{4})`)
	wikiYearHeading     = regexp.MustCompile(`^===\s*([0-9]{4})\s*===\s*$`)
	wikiCellAttributes  = regexp.MustCompile(`^\s*(?:[a-z-]+\s*=\s*"[^"]*"\s*)+\|`)
	wikiRefs            = regexp.MustCompile(`(?s)<ref[^>/]*/>|<ref[^>]*>.*?</ref>|\{\{[^{}]*\}\}|<[^>]+>|'''?`)
	wrestlingWikiNXT    = "FFFF80" // NXT-branded rows
	wrestlingWikiAAA    = "B9E2C9" // co-produced with AAA
	wikiHasLetter       = regexp.MustCompile(`\p{L}`)
	wrestlingNameNoise  = regexp.MustCompile(`[^\p{L}0-9]+`)
	wrestlingYearInName = regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)
)

type wrestlingWikiEvent struct {
	ID      string // wwe:2026-01-24
	Date    string
	Name    string // "WWE Saturday Night's Main Event 2026"
	Display string // Wikipedia's name, "Saturday Night's Main Event"
	Brand   string // WWE, NXT or AEW

	Poster, Background, Description string
}

func (e wrestlingWikiEvent) eventID() string {
	return strings.ToLower(e.Brand) + ":" + e.Date
}

// wikiCell is a table cell's text without attributes, references and markup.
func wikiCell(line string) string {
	text := strings.TrimLeft(line, "|!")
	if !strings.HasPrefix(strings.TrimSpace(text), "[[") {
		text = wikiCellAttributes.ReplaceAllString(text, "")
	}
	return strings.TrimSpace(wikiRefs.ReplaceAllString(text, ""))
}

// wikiLinkText is a cell's first link's text, or its plain text.
func wikiLinkText(cell string) string {
	if link := ufcWikiLink.FindStringSubmatch(cell); link != nil {
		if link[2] != "" {
			return strings.TrimSpace(link[2])
		}
		return strings.TrimSpace(link[1])
	}
	return strings.TrimSpace(strings.NewReplacer("[[", "", "]]", "").Replace(cell))
}

// parseWrestlingEvents reads the "Past events" tables of WWE's and AEW's
// event lists: WWE has one table per year (id Past_events_2026) with the date
// first, AEW a "===2026===" heading per year with the event as row header.
func parseWrestlingEvents(wikitext, defaultBrand string) []wrestlingWikiEvent {
	start := strings.Index(wikitext, "==Past events==")
	if start < 0 {
		return nil
	}
	section := wikitext[start+len("==Past events=="):]
	if end := regexp.MustCompile(`\n==[^=]`).FindStringIndex(section); end != nil {
		section = section[:end[0]]
	}
	events := []wrestlingWikiEvent{}
	seen := map[string]int{}
	year := ""
	for i, block := range strings.Split(section, "\n{|") {
		// A block is a table and the text up to the next one, where AEW's
		// heading of the next table's year stands.
		table, tail := "", block
		if i > 0 {
			table, tail = block, ""
			if end := strings.Index(block, "\n|}"); end >= 0 {
				table, tail = block[:end], block[end:]
			}
		}
		tableYear := year
		for _, line := range strings.Split(tail, "\n") {
			if m := wikiYearHeading.FindStringSubmatch(line); m != nil {
				year = m[1]
			}
		}
		if m := wikiTableYear.FindStringSubmatch(strings.SplitN(table, "\n", 2)[0]); m != nil {
			tableYear = m[1]
		}
		if table == "" || tableYear == "" {
			continue
		}
		for _, row := range strings.Split(table, "\n|-")[1:] {
			lines := strings.Split(row, "\n")
			style := lines[0]
			if strings.Contains(style, wrestlingWikiAAA) && !strings.Contains(row, "Worlds Collide") {
				continue // an AAA event, uploaded as AAA
			}
			var header string
			cells := []string{}
			for _, line := range lines[1:] {
				switch {
				case strings.HasPrefix(line, "!") && strings.Contains(line, `scope="row"`):
					header = wikiCell(line)
				case strings.HasPrefix(line, "|") && !strings.HasPrefix(line, "|}") && !strings.HasPrefix(line, "|+"):
					cells = append(cells, wikiCell(line))
				}
			}
			dateIndex, month, day := -1, "", ""
			for i, cell := range cells {
				if m := wikiMonthDay.FindStringSubmatch(cell); m != nil {
					dateIndex, month, day = i, m[1], m[2]
					break
				}
			}
			if dateIndex < 0 {
				continue
			}
			eventCell := header
			if eventCell == "" && dateIndex+1 < len(cells) {
				eventCell = cells[dateIndex+1]
			}
			display := strings.Join(strings.Fields(wikiLinkText(eventCell)), " ")
			// A second night's row names its main match, not the event.
			if !wikiHasLetter.MatchString(display) || strings.Contains(strings.ToLower(display), " vs") ||
				strings.Contains(strings.ToLower(eventCell), " vs") || len(display) > 80 {
				continue
			}
			parsed, err := time.Parse("2006 January 2", tableYear+" "+month+" "+day)
			if err != nil {
				continue
			}
			brand := defaultBrand
			if strings.Contains(style, wrestlingWikiNXT) || strings.HasPrefix(display, "NXT ") {
				brand = "NXT"
			}
			event := wrestlingWikiEvent{Date: parsed.Format("2006-01-02"), Display: display, Brand: brand}
			name := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(display, "WWE "), "NXT "), "AEW "))
			event.Name = brand + " " + name
			if brand == "NXT" {
				event.Name = "WWE NXT " + name // uploads say WWE.NXT.Halloween.Havoc.2026
			}
			// "Royal Rumble 2026", but "WrestleMania 42" carries its number.
			if !strings.ContainsAny(name, "0123456789") {
				event.Name += " " + tableYear
			}
			event.ID = event.eventID()
			seen[event.ID]++
			if n := seen[event.ID]; n > 1 {
				event.ID += "-" + strconv.Itoa(min(n, 9))
			}
			events = append(events, event)
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Date > events[j].Date })
	return events
}

func (a *addon) wrestlingWikiEvents(ctx context.Context, p wrestlingPromotion) ([]wrestlingWikiEvent, error) {
	address := a.wrestling.wikiURL + "?" + url.Values{"action": {"parse"}, "page": {p.Wiki}, "prop": {"wikitext"}, "format": {"json"}, "formatversion": {"2"}, "redirects": {"1"}}.Encode()
	var body struct {
		Parse struct {
			Wikitext string `json:"wikitext"`
		} `json:"parse"`
	}
	if err := a.ufc.getJSON(ctx, address, &body); err != nil {
		return nil, err
	}
	events := parseWrestlingEvents(body.Parse.Wikitext, p.Name)
	if len(events) == 0 {
		return nil, errors.New("the event list had no events")
	}
	return events, nil
}

// wrestlingNameWords are an event name's significant words for matching it
// with TMDB's entry.
func wrestlingNameWords(name string) map[string]bool {
	words := map[string]bool{}
	for _, word := range strings.Fields(wrestlingNameNoise.ReplaceAllString(strings.ToLower(name), " ")) {
		switch word {
		case "wwe", "nxt", "aew", "the", "of", "in", "and", "x", "present", "presents":
			continue
		}
		if !wrestlingYearInName.MatchString(word) {
			words[word] = true
		}
	}
	return words
}

// wrestlingTMDBMatch is TMDB's entry of the event: within a day of its date,
// not a side show, sharing the most name words.
func wrestlingTMDBMatch(event wrestlingWikiEvent, pool map[int]tmdbEventResult) (tmdbEventResult, bool) {
	day, err := time.Parse("2006-01-02", event.Date)
	if err != nil {
		return tmdbEventResult{}, false
	}
	want := wrestlingNameWords(event.Display)
	var best tmdbEventResult
	bestScore := 0
	for _, result := range pool {
		released, err := time.Parse("2006-01-02", result.ReleaseDate)
		if err != nil || released.Sub(day) > 24*time.Hour || day.Sub(released) > 24*time.Hour || wrestlingSideShow.MatchString(result.Title) {
			continue
		}
		score := 0
		for word := range wrestlingNameWords(result.Title) {
			if want[word] {
				score++
			}
		}
		if score == 0 {
			continue
		}
		score *= 2
		if result.Backdrop != "" {
			score++
		}
		if score > bestScore {
			best, bestScore = result, score
		}
	}
	return best, bestScore > 0
}

// wrestlingWikiRow lists the promotion's aired events from Wikipedia, newest
// first, with TMDB's artwork where TMDB has the event.
func (a *addon) wrestlingWikiRow(ctx context.Context, p wrestlingPromotion, now time.Time) ([]map[string]any, error) {
	events, err := a.wrestlingWikiEvents(ctx, p)
	if err != nil {
		return nil, err
	}
	pool, _ := a.wrestlingTMDBPool(ctx, p, now)
	today := ufcAiredToday(now)
	metas := []map[string]any{}
	listed := map[string]wrestlingWikiEvent{}
	order := []string{}
	for _, event := range events {
		if len(order) >= wrestlingEventLimit {
			break
		}
		if event.Date > today {
			continue
		}
		if match, ok := wrestlingTMDBMatch(event, pool); ok {
			if match.Poster != "" {
				event.Poster = "https://image.tmdb.org/t/p/w500" + match.Poster
			}
			if match.Backdrop != "" {
				event.Background = tmdbImageBase + match.Backdrop
			}
			event.Description = strings.TrimSpace(match.Overview)
		} else if found, ok := a.wrestlingTMDBSearch(ctx, event); ok {
			event.Poster, event.Background, event.Description = found.Poster, found.Background, found.Description
		}
		listed[event.ID] = event
		order = append(order, event.ID)
	}
	// An event TMDB lacks borrows the newest poster of its brand.
	posters := map[string]string{}
	for _, id := range order {
		if event := listed[id]; event.Poster != "" && posters[event.Brand] == "" {
			posters[event.Brand] = event.Poster
		}
	}
	for _, id := range order {
		event := listed[id]
		if event.Poster == "" {
			event.Poster = firstNonEmpty(posters[event.Brand], posters["WWE"], posters["AEW"])
			listed[id] = event
		}
		metas = append(metas, wrestlingWikiMeta(event, false))
	}
	a.wrestling.mu.Lock()
	if a.wrestling.events == nil {
		a.wrestling.events = map[string]wrestlingWikiEvent{}
	}
	for id, event := range listed {
		a.wrestling.events[id] = event
	}
	a.wrestling.mu.Unlock()
	return metas, nil
}

// wrestlingTMDBSearch asks TMDB for an event the company lists missed,
// by Wikipedia's name and year.
func (a *addon) wrestlingTMDBSearch(ctx context.Context, event wrestlingWikiEvent) (wrestlingWikiEvent, bool) {
	var body struct {
		Results []tmdbEventResult `json:"results"`
	}
	params := url.Values{"query": {event.Display}, "primary_release_year": {event.Date[:4]}, "include_adult": {"false"}}
	if err := a.tmdb.getJSON(ctx, "/search/movie?"+params.Encode(), &body); err != nil {
		return event, false
	}
	pool := map[int]tmdbEventResult{}
	for _, result := range body.Results {
		pool[result.ID] = result
	}
	match, ok := wrestlingTMDBMatch(event, pool)
	if !ok {
		return event, false
	}
	if match.Poster != "" {
		event.Poster = "https://image.tmdb.org/t/p/w500" + match.Poster
	}
	if match.Backdrop != "" {
		event.Background = tmdbImageBase + match.Backdrop
	}
	event.Description = strings.TrimSpace(match.Overview)
	return event, true
}

func wrestlingWikiMeta(event wrestlingWikiEvent, full bool) map[string]any {
	meta := map[string]any{"id": event.ID, "type": "movie", "name": event.Name, "poster": event.Poster,
		"releaseInfo": event.Date[:4], "released": event.Date + "T00:00:00.000Z", "genres": []string{"Wrestling"}}
	if event.Background != "" {
		meta["background"] = event.Background
	}
	if event.Description != "" {
		meta["description"] = event.Description
	}
	if full {
		meta["behaviorHints"] = map[string]any{"defaultVideoId": event.ID}
	}
	return meta
}

// wrestlingEventByID finds a listed event, building the rows when the
// addon restarted since.
func (a *addon) wrestlingEventByID(ctx context.Context, id string) (wrestlingWikiEvent, bool) {
	m := wrestlingIDPattern.FindStringSubmatch(id)
	if m == nil || !a.wrestlingEnabled() || a.wrestling.wikiURL == "" {
		return wrestlingWikiEvent{}, false
	}
	lookup := func() (wrestlingWikiEvent, bool) {
		a.wrestling.mu.Lock()
		defer a.wrestling.mu.Unlock()
		event, ok := a.wrestling.events[id]
		return event, ok
	}
	if event, ok := lookup(); ok {
		return event, true
	}
	for _, p := range wrestlingPromotions {
		if (m[1] == "aew") == (p.ID == "aew") {
			a.wrestlingMetas(ctx, p, "movie")
		}
	}
	return lookup()
}

func (a *addon) wrestlingMetaResponse(w http.ResponseWriter, r *http.Request, id string) {
	event, ok := a.wrestlingEventByID(r.Context(), id)
	if !ok {
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, int(time.Hour.Seconds()), map[string]any{"meta": wrestlingWikiMeta(event, true)})
}

// wrestlingSearchEventID is the event_id Media Manager searches by.
func wrestlingSearchEventID(id string) string {
	if m := wrestlingIDPattern.FindStringSubmatch(id); m != nil {
		return m[1] + ":" + m[2]
	}
	return ""
}
