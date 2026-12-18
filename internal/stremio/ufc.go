package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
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
