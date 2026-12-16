package stremio

import (
	"context"
	"encoding/json"
	"errors"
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

// fights lists the fetched fights, newest first, and whether every day of
// the period has been fetched.
func (a *addon) boxingFights() ([]boxingFight, bool) {
	c := &a.boxing
	c.ensure()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clock()
	complete := c.pendingLocked(now) == ""
	if !complete {
		select {
		case c.nudged <- struct{}{}:
		default:
		}
	}
	oldest := now.UTC().AddDate(0, 0, -boxingDays).Format("2006-01-02")
	fights := []boxingFight{}
	for date, day := range c.days {
		if date < oldest {
			continue
		}
		fights = append(fights, day.Fights...)
	}
	sort.Slice(fights, func(i, j int) bool {
		if fights[i].Date != fights[j].Date {
			return fights[i].Date > fights[j].Date
		}
		return fights[i].ID > fights[j].ID
	})
	return fights, complete
}

func (a *addon) boxingFightByID(id string) (boxingFight, bool) {
	if !boxingIDPattern.MatchString(id) || !a.boxingEnabled() {
		return boxingFight{}, false
	}
	a.boxing.ensure()
	a.boxing.mu.Lock()
	defer a.boxing.mu.Unlock()
	for _, day := range a.boxing.days {
		for _, fight := range day.Fights {
			if fight.id() == id {
				return fight, true
			}
		}
	}
	return boxingFight{}, false
}

func (a *addon) boxingMeta(fight boxingFight, full bool) map[string]any {
	meta := map[string]any{"id": fight.id(), "type": "movie", "name": fight.Name, "poster": firstNonEmpty(fight.Poster, boxingFallbackPoster),
		"releaseInfo": fight.Date[:4], "released": fight.Date + "T00:00:00.000Z", "genres": []string{"Boksning"}}
	if fight.Background != "" {
		meta["background"] = fight.Background
	}
	if description := strings.TrimSpace(strings.TrimSpace(fight.Venue + "\n\n" + fight.Description)); description != "" {
		meta["description"] = description
	}
	if full {
		meta["behaviorHints"] = map[string]any{"defaultVideoId": fight.id()}
	}
	return meta
}

func boxingRowID() string { return "boxing-fights" }

// boxingShelf is the manifest type (Nuvio Discover Type) of the boxing row.
const boxingShelf = "Boksning"

func (a *addon) boxingManifestRows() []map[string]any {
	if !a.boxingEnabled() {
		return nil
	}
	return []map[string]any{{"type": boxingShelf, "id": boxingRowID(), "name": "Seneste kampe", "showInHome": false, "extra": []map[string]any{{"name": "skip", "isRequired": false}}}}
}

func (a *addon) boxingRow() ([]map[string]any, bool) {
	fights, complete := a.boxingFights()
	today := a.boxing.clock().UTC().Format("2006-01-02")
	metas := []map[string]any{}
	for _, fight := range fights {
		if len(metas) >= boxingRowLimit {
			break
		}
		if fight.Date > today || (a.boxing.check != nil && !fight.Checked.IsZero() && fight.Streams == 0) {
			continue // not fought yet, or nobody uploaded it
		}
		if a.boxing.check != nil && fight.Checked.IsZero() {
			complete = false
		}
		metas = append(metas, a.boxingMeta(fight, false))
	}
	return metas, complete
}

func (a *addon) boxingCatalog(w http.ResponseWriter, r *http.Request, kind, catalogID, extraRaw string) bool {
	if catalogID != boxingRowID() {
		return false
	}
	if !a.boxingEnabled() || (kind != "movie" && kind != boxingShelf) {
		http.NotFound(w, r)
		return true
	}
	extra, _ := url.ParseQuery(extraRaw)
	skip, _ := strconv.Atoi(extra.Get("skip"))
	metas, complete := a.boxingRow()
	if skip > 0 {
		metas = []map[string]any{}
	}
	maxAge := int(time.Hour.Seconds())
	if !complete {
		maxAge = int(ufcPendingTTL.Seconds())
	}
	writeJSON(w, http.StatusOK, maxAge, map[string]any{"metas": metas})
	return true
}

func (a *addon) boxingMetaResponse(w http.ResponseWriter, id string) {
	fight, ok := a.boxingFightByID(id)
	if !ok {
		writeJSON(w, http.StatusBadGateway, 0, map[string]any{"err": "meta unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, int(time.Hour.Seconds()), map[string]any{"meta": a.boxingMeta(fight, true)})
}

// boxingFolder is the Boxing tile, with the newest fight's artwork as cover.
func (a *addon) boxingFolder() (nuvioFolder, bool) {
	if !a.boxingEnabled() {
		return nuvioFolder{}, false
	}
	folder := nuvioFolder{ID: "mm-boxing", Title: "Boksning", TileShape: "LANDSCAPE", CoverEmoji: "🥊", Sources: []nuvioSource{
		{Provider: "addon", AddonID: a.manifestID(), Type: boxingShelf, CatalogID: boxingRowID()},
	}}
	metas, _ := a.boxingRow()
	for _, meta := range metas {
		if background, _ := meta["background"].(string); background != "" {
			folder.CoverImageURL, folder.HeroBackdropURL, folder.CoverEmoji = background, background, ""
			break
		}
	}
	return folder, true
}

// boxingStreams asks Media Manager's stream search how many uploads a fight
// has. A search with a provider still loading counts only when it found
// something; one that is unavailable (often) does not hold the answer up.
func (a *addon) boxingStreams(ctx context.Context, fight boxingFight) (int, error) {
	year, _ := strconv.Atoi(fight.Date[:4])
	in := map[string]any{"kind": "movie", "event_id": boxingIDPrefix + fight.Date, "title": fight.Name, "year": year}
	var result usenetResults
	if err := a.mm.do(ctx, "POST", "/api/v1/streaming/search", in, &result); err != nil {
		return 0, err
	}
	if len(result.Releases) == 0 {
		for _, provider := range result.Providers {
			if provider.State == "deferred" {
				return 0, errors.New("a provider is still loading")
			}
		}
	}
	return len(result.Releases), nil
}
