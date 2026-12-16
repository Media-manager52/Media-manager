package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The UFC tile in the Wrestling & UFC collection. TMDB and IMDb list only a
// fraction of UFC's cards (TMDB had 26, the newest from March 2026), so the
// event list comes from Wikipedia's "List of UFC events", which has every
// card with its date within hours, and the artwork and preview text from
// TheSportsDB. Each card gets its own id, ufc:<date>; Media Manager searches
// it by card number or fighters (event_id), so no IMDb title is needed.

const (
	ufcIDPrefix        = "ufc:"
	ufcRowTTL          = 6 * time.Hour
	ufcPendingTTL      = 2 * time.Minute // artwork is still being fetched
	ufcErrorTTL        = 15 * time.Minute
	ufcBigEventLimit   = 40
	ufcFightNightLimit = 60
	ufcArtworkTTL      = 30 * 24 * time.Hour
	ufcRecentDays      = 14 // newer cards get artwork later, so retry daily
	ufcLeagueID        = "4443"
	ufcFallbackPoster  = "https://r2.thesportsdb.com/images/media/league/badge/bewnz31717531281.png"
)

var (
	ufcIDPattern       = regexp.MustCompile(`^ufc:[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	ufcWikiLink        = regexp.MustCompile(`\[\[([^\]|]+)(?:\|([^\]]+))?\]\]`)
	ufcWikiDate        = regexp.MustCompile(`\{\{dts\|([0-9]{4})\|([A-Za-z]+|[0-9]{1,2})\|([0-9]{1,2})\}\}`)
	ufcWikiMarkup      = regexp.MustCompile(`\{\{[^}]*\}\}|<ref[^>]*/>|<ref.*?</ref>|'''?`)
	ufcFightNightName  = regexp.MustCompile(`(?i)^UFC\s+(?:Fight\s+Night|on\s+(?:ESPN|ABC|FOX|FX|Fuel|Versus))\b`)
	ufcFightNightNo    = regexp.MustCompile(`(?i)^UFC\s+Fight\s+Night\s+([0-9]{1,3})\b`)
	ufcFightNightColon = regexp.MustCompile(`(?i)^UFC\s+Fight\s+Night\s*:\s*`)
)

type ufcEvent struct {
	Date string // YYYY-MM-DD, the local date of the card as Wikipedia lists it
	Name string // "UFC 334: Gane vs. Hokit", "UFC Fight Night: Procházka vs. Stirling"
}

func (e ufcEvent) id() string              { return ufcIDPrefix + e.Date }
func (e ufcEvent) fightNight() bool        { return ufcFightNightName.MatchString(e.Name) }
func (e ufcEvent) year() int               { y, _ := strconv.Atoi(e.Date[:4]); return y }
func (e ufcEvent) aired(today string) bool { return e.Date <= today }

// ufcArtwork is saved to disk, so a restart does not fetch it again.
type ufcArtwork struct {
	Event       string    `json:"event,omitempty"` // TheSportsDB's name, "UFC Fight Night 294 Procházka vs Stirling"
	Poster      string    `json:"poster,omitempty"`
	Background  string    `json:"background,omitempty"`
	Description string    `json:"description,omitempty"`
	Venue       string    `json:"venue,omitempty"`
	Until       time.Time `json:"until"`
}

type ufcCache struct {
	mu          sync.Mutex
	events      []ufcEvent
	eventsUntil time.Time
	build       sync.Mutex
	artwork     map[string]ufcArtwork
	artVersion  uint64
	artWriter   orderedFileWriter
	artRetrier  snapshotRetrier
	queued      map[string]bool
	queue       chan ufcEvent
	path        string // saved artwork; empty keeps it in memory only
	start       sync.Once

	client     *http.Client
	eventsURL  string
	artworkURL string
	gate       *sportsDBGate
}

func (a *addon) ufcEnabled() bool { return !a.cfg.KidsMode && a.ufc.eventsURL != "" }

// idPrefixes are the title ids the addon answers meta and streams for.
func (a *addon) idPrefixes() []string {
	prefixes := []string{"tt", tmdbIDPrefix}
	if a.ufcEnabled() {
		prefixes = append(prefixes, ufcIDPrefix)
	}
	if a.boxingEnabled() {
		prefixes = append(prefixes, boxingIDPrefix)
	}
	if a.wrestlingEnabled() && a.wrestling.wikiURL != "" {
		prefixes = append(prefixes, "wwe:", "nxt:", "aew:")
	}
	return prefixes
}

func (c *ufcCache) httpClient() *http.Client {
	if c.client != nil {
		return c.client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *ufcCache) getJSON(ctx context.Context, address string, out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	// Wikipedia asks API clients for a descriptive User-Agent.
	request.Header.Set("User-Agent", "MediaManagerStremioAddon/"+addonVersion+" (self-hosted)")
	response, err := c.httpClient().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", request.URL.Host, response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(out)
}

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

// ufcDisplayName adds the Fight Night number TheSportsDB knows to
// Wikipedia's name: "UFC Fight Night 294: Procházka vs. Stirling".
func ufcDisplayName(event ufcEvent, art ufcArtwork) string {
	if m := ufcFightNightNo.FindStringSubmatch(art.Event); m != nil && ufcFightNightColon.MatchString(event.Name) {
		return "UFC Fight Night " + m[1] + ": " + ufcFightNightColon.ReplaceAllString(event.Name, "")
	}
	return event.Name
}

func (a *addon) ufcMeta(event ufcEvent, full bool) (map[string]any, bool) {
	art, known := a.ufc.artworkFor(event)
	meta := map[string]any{"id": event.id(), "type": "movie", "name": ufcDisplayName(event, art), "poster": firstNonEmpty(art.Poster, ufcFallbackPoster),
		"releaseInfo": strconv.Itoa(event.year()), "released": event.Date + "T00:00:00.000Z", "genres": []string{"UFC"}}
	if art.Background != "" {
		meta["background"] = art.Background
	}
	description := art.Description
	if art.Venue != "" {
		description = strings.TrimSpace(art.Venue + "\n\n" + description)
	}
	if description != "" {
		meta["description"] = description
	}
	if full {
		meta["behaviorHints"] = map[string]any{"defaultVideoId": event.id()}
	}
	return meta, known
}

func ufcBigEventsRowID() string  { return "ufc-events" }
func ufcFightNightRowID() string { return "ufc-fight-nights" }

// ufcShelf is the manifest type (Nuvio Discover Type) of the UFC rows.
const ufcShelf = "UFC"

func (a *addon) ufcManifestRows() []map[string]any {
	if !a.ufcEnabled() {
		return nil
	}
	extra := []map[string]any{{"name": "skip", "isRequired": false}}
	return []map[string]any{
		{"type": ufcShelf, "id": ufcBigEventsRowID(), "name": "Store events", "showInHome": false, "extra": extra},
		{"type": ufcShelf, "id": ufcFightNightRowID(), "name": "Fight Nights", "showInHome": false, "extra": extra},
	}
}

// ufcRow lists a tab's aired cards, newest first. complete is false while
// some artwork is still being fetched.
func (a *addon) ufcRow(ctx context.Context, fightNights bool, now time.Time) ([]map[string]any, bool) {
	metas, complete, _ := a.ufcRowWithError(ctx, fightNights, now)
	return metas, complete
}

func (a *addon) ufcRowWithError(ctx context.Context, fightNights bool, now time.Time) ([]map[string]any, bool, error) {
	events, err := a.ufcEvents(ctx)
	today := ufcAiredToday(now)
	limit := ufcBigEventLimit
	if fightNights {
		limit = ufcFightNightLimit
	}
	metas := []map[string]any{}
	complete := true
	for _, event := range events {
		if len(metas) >= limit {
			break
		}
		if !event.aired(today) || event.fightNight() != fightNights {
			continue
		}
		meta, known := a.ufcMeta(event, false)
		complete = complete && known
		metas = append(metas, meta)
	}
	return metas, complete, err
}

func (a *addon) ufcCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != ufcBigEventsRowID() && catalogID != ufcFightNightRowID() {
		return false
	}
	if !a.ufcEnabled() || (kind != "movie" && kind != ufcShelf) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, complete, err := a.ufcRowWithError(r.Context(), catalogID == ufcFightNightRowID(), time.Now())
	if skip > 0 {
		metas = []map[string]any{} // each tab is one page
	}
	maxAge := int(time.Hour.Seconds())
	if !complete {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	if err != nil {
		if r.Context().Err() != nil {
			markInternalHeader(w, noStoreHeader)
			maxAge = 0
		} else if a.catalogRowDegraded(w, r, catalogID, err) {
			maxAge = rowFailureMaxAge
		}
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"metas": metas})
	return true
}

// ufcMetaResponse answers the meta resource for a ufc:<date> id.
func (a *addon) ufcMetaResponse(w http.ResponseWriter, r *http.Request, id string) {
	event, ok := a.ufcEventByID(r.Context(), id)
	if !ok || !a.ufcEnabled() {
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	meta, known := a.ufcMeta(event, true)
	maxAge := int(time.Hour.Seconds())
	if !known {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"meta": meta})
}

// ufcFolder is the UFC tile: big events (numbered cards and specials) and
// Fight Nights as tabs, with the newest card's artwork as its cover.
func (a *addon) ufcFolder(ctx context.Context) (nuvioFolder, bool) {
	return a.ufcFolderWithArt(ctx, a.loadArtManifest())
}

func (a *addon) ufcFolderWithArt(ctx context.Context, art map[string]artEntry) (nuvioFolder, bool) {
	if !a.ufcEnabled() {
		return nuvioFolder{}, false
	}
	folder := nuvioFolder{ID: "mm-ufc", Title: "UFC", TileShape: "LANDSCAPE", CoverEmoji: "🥊", Sources: []nuvioSource{
		{Provider: "addon", AddonID: a.manifestID(), Type: ufcShelf, CatalogID: ufcBigEventsRowID()},
		{Provider: "addon", AddonID: a.manifestID(), Type: ufcShelf, CatalogID: ufcFightNightRowID()},
	}}
	if a.hasCompleteArt(folder.ID, art) {
		return folder, true
	}
	events, _ := a.ufcEvents(ctx)
	today := ufcAiredToday(time.Now())
	for _, event := range events {
		if event.aired(today) && !event.fightNight() {
			a.ufc.artworkNow(ctx, event) // the collection is cached for hours
			break
		}
	}
	metas, _ := a.ufcRow(ctx, false, time.Now())
	for _, meta := range metas {
		if background, _ := meta["background"].(string); background != "" {
			folder.CoverImageURL, folder.HeroBackdropURL, folder.CoverEmoji = background, background, ""
			break
		}
	}
	return folder, true
}
