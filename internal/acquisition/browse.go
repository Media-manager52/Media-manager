package acquisition

// Interactive browsing shares the production Newznab adapter and durable budget
// scheduler, but never creates an acquisition workflow or selects a release.
import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/indexers"
)

var ErrBrowseExpired = errors.New("release choice expired; refresh the stream list")
var ErrBrowseInput = errors.New("invalid streaming search")
var browseIMDb = regexp.MustCompile(`^tt[0-9]{1,10}$`)

const (
	// Every provider gets its own goroutine so a slow pacing wait on one
	// indexer cannot serialize the remaining providers. The shared scheduler
	// still enforces the real global and per-indexer request limits.
	browseProviderConcurrency = indexers.BrowseConcurrency
	// Optional details/NFO lookups enrich a release only when the provider
	// search omitted the fields. Keep that work off the critical path when a
	// provider is slow.
	browseEnrichmentTimeout = 5 * time.Second
	// A background NFO request may wait for the provider's pacing; it never
	// delays a stream list. At most a few run at once.
	backgroundNFOTimeout = 30 * time.Second
	maxBackgroundNFO     = 4
	// Bounded retention for interactive choices and search results. Evict the
	// oldest entries instead of failing every new search once a heavy viewer
	// has opened enough titles.
	maxBrowseChoices = 10000
	maxBrowseCache   = 128
	// providerAnswerTTL keeps each provider's last answer for a title as long
	// as a complete stream list is cached, so a list rebuilt after a slow
	// provider answered late does not ask the fast providers again.
	providerAnswerTTL = 5 * time.Minute
	// seasonCacheTTL keeps a season search for a binge. A missing episode in a
	// cached season still triggers the exact episode search.
	seasonCacheTTL = 2 * time.Hour
)

type BrowseInput struct {
	Kind catalog.MediaKind `json:"kind"`
	IMDb string            `json:"imdb_id,omitempty"`
	// TMDB identifies titles that have no IMDb id, such as many new Danish
	// series; it is used only when imdb_id is empty.
	TMDB  uint32 `json:"tmdb_id,omitempty"`
	Title string `json:"title"`
	// EnglishTitle and DanishTitle are the title's other names on TMDB
	// (Another Round for Druk, Vaiana for Moana). An upload may use either;
	// the identity and year checks are the same for every name.
	EnglishTitle string `json:"english_title,omitempty"`
	DanishTitle  string `json:"danish_title,omitempty"`
	Year         uint16 `json:"year"`
	Season       uint16 `json:"season"`
	Episode      uint16 `json:"episode"`
	// AiredAt is the episode's broadcast time (RFC 3339) from the viewer's
	// metadata. Wrestling shows are uploaded by air date, not by episode.
	AiredAt string `json:"aired_at,omitempty"`
	// Event identifies a sports event that has neither an IMDb nor a TMDB
	// title (most new UFC Fight Nights), such as "ufc:2026-11-21". It is used
	// only for a sports event movie, which is searched by its title (a fight
	// card by its number or fighters), never by an identity.
	Event string `json:"event_id,omitempty"`
	// Background marks pre-measuring searches so live viewer searches always
	// keep dedicated concurrency slots ahead of background work.
	Background bool `json:"background,omitempty"`
	// AudioPriority asks for a paced spoken-language lookup during a
	// children's background search. It never changes the search identity.
	AudioPriority bool `json:"audio_priority,omitempty"`
}

var browseEvent = regexp.MustCompile(`^[a-z]{2,12}:[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func (in BrowseInput) Valid() bool {
	identified := browseIMDb.MatchString(in.IMDb) || (in.IMDb == "" && in.TMDB > 0 && in.TMDB <= 1_000_000_000)
	if in.Event != "" {
		_, boxing := parseBoxingCard(in)
		identified = in.IMDb == "" && in.TMDB == 0 && browseEvent.MatchString(in.Event) && in.Kind == catalog.KindMovie &&
			(sportsEventTitle.MatchString(strings.TrimSpace(in.Title)) || boxing)
	}
	return identified && len(strings.TrimSpace(in.Title)) > 0 && len(in.Title) <= 250 && len(in.EnglishTitle) <= 250 && len(in.DanishTitle) <= 250 && in.Year >= 1880 && in.Year <= 2200 &&
		((in.Kind == catalog.KindMovie && in.Season == 0 && in.Episode == 0) || (in.Kind == catalog.KindSeries && in.Season > 0 && in.Season <= 999 && in.Episode > 0 && in.Episode <= 9999)) &&
		(in.AiredAt == "" || (in.Kind == catalog.KindSeries && len(in.AiredAt) <= 40 && len(in.airDates()) > 0))
}

// airDates are the calendar dates an episode can be named by: the US Eastern
// date first (WWE, AEW and UFC are American broadcasts; SmackDown on Friday
// night is 04:00 UTC on Saturday), then the UTC date.
func (in BrowseInput) airDates() []string {
	aired, err := time.Parse(time.RFC3339, strings.TrimSpace(in.AiredAt))
	if err != nil || aired.Year() < 1900 || aired.Year() > 2200 {
		return nil
	}
	dates := []string{aired.UTC().Format("2006-01-02")}
	if eastern, err := time.LoadLocation("America/New_York"); err == nil {
		if local := aired.In(eastern).Format("2006-01-02"); local != dates[0] {
			dates = []string{local, dates[0]}
		}
	}
	return dates
}

// identities returns the external identity the viewer supplied: the IMDb id
// when present, otherwise the TMDB id.
func (in BrowseInput) identities() []catalog.ExternalIdentity {
	if in.Event != "" {
		return nil
	}
	if in.IMDb != "" {
		return []catalog.ExternalIdentity{{Namespace: "imdb", Value: in.IMDb, State: catalog.IdentityVerified, Source: "addon"}}
	}
	return []catalog.ExternalIdentity{{Namespace: "tmdb", Value: strconv.FormatUint(uint64(in.TMDB), 10), State: catalog.IdentityVerified, Source: "addon"}}
}

func (in BrowseInput) identityKey() string {
	if in.Event != "" {
		return "event:" + in.Event
	}
	if in.IMDb != "" {
		return in.IMDb
	}
	return "tmdb:" + strconv.FormatUint(uint64(in.TMDB), 10)
}
