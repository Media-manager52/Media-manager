package stremio

import (
	"regexp"
	"sync"
	"sync/atomic"
	"time"
)

const catalogPageSize = 100

var (
	releaseIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)
	imdbPattern      = regexp.MustCompile(`^tt[0-9]{1,10}$`)
	episodeToken     = regexp.MustCompile(` \([0-9]{4}\) - S([0-9]{2,3})E([0-9]{2,4})(?:-E([0-9]{2,4}))?(?: - |\.| \[)`)
	finishedStates   = map[string]bool{"plex_confirmed": true, "cancelled": true}
	stateLabels      = map[string]string{"monitored": "Overvåges", "waiting": "Venter på en udgivelse", "searching": "Søger", "candidate_selected": "Udgivelse valgt", "submitting": "Sendes til AltMount", "transport_unknown": "Tjekker AltMount", "queued": "I kø i AltMount", "streaming_ready": "Klar i AltMount", "import_complete": "Importeret", "verifying": "Kontrolleres", "publishing": "Udgives", "plex_scanning": "Venter på Plex", "needs_attention": "Kræver handling", "held": "Afventer", "blocked": "Blokeret", "quarantined": "I karantæne", "plex_confirmed": "Tilgængelig", "cancelled": "Annulleret"}
	requestPageNote  = "Åbn i en browser for at se status eller stille en anmodning"
)

type addon struct {
	usenet   *usenetService
	cfg      config
	mm       *mediaManager
	cinemeta cinemeta
	tmdb     *tmdbResolver
	tvdb     *tvdbClient // optional episode-list enrichment
	share    *plexShare  // nil when no Plex share is configured
	// live holds the settings the owner can change on the website.
	live *liveProfile
	// watchlist holds Min liste per person (nil without PostgreSQL).
	watchlist WatchlistBackend
	// failures stores title-scoped releases that repeatedly failed.
	failures ReleaseFailureBackend
	// minSide counts the Min side form posts per token (nil: unlimited).
	minSide *minSideLimiter
	// insights reads measured upload statistics when wired by
	// cmd/media-manager; nil keeps exploring unchanged.
	insights           MeasurementInsightsBackend
	reliabilityMu      sync.Mutex
	reliabilityRanks   map[string]int
	reliabilityAt      time.Time
	reliabilityLoaded  bool
	reliabilityLoading bool
	reliabilityWait    chan struct{}
	// catalogSet holds the curated catalog settings; SaveCatalogConfig
	// swaps it when the owner saves new settings, without a restart.
	catalogSet       atomic.Pointer[catalogSet]
	snapshot         atomic.Pointer[catalogSnapshot]
	snapshotReloadMu sync.Mutex
	snapshotStamp    string
	teen             teenSection
	// catalogWake makes runCatalogRefresh check at once; catalogTried is when
	// the last catalog build read the settings (Unix nanoseconds).
	catalogWake  chan struct{}
	catalogTried atomic.Int64

	// rowHealth records rows whose last build failed; rowHook lets a test
	// make a named manifest row builder fail.
	rowHealth rowHealth
	rowHook   func(name string)

	filesMu   sync.Mutex
	files     map[string]cachedFile
	kidsMedia map[string]cachedMediaTarget

	streamsMu    sync.Mutex
	streamsCache map[string]streamCacheEntry
	streamLoads  map[string]*streamLoad
	// libraryDanish: per title in kids mode, a library file has Danish speech (premeasure.go).
	libraryDanish map[string]bool

	requestLocks sync.Map // request key -> *sync.Mutex

	metaCache  titleCache
	titleQueue *titleQueue
	episodes   *episodeSchedule // empty without episode rows

	collectionsMu    sync.Mutex
	wrestling        wrestlingCache
	ufc              ufcCache
	boxing           boxingCache
	sportsDB         *sportsDBGate // shared by the UFC and boxing menus
	collectionsCache []byte
	collectionsUntil time.Time
	readyMu          sync.Mutex
	readyCache       map[string]readyCacheEntry
	probes           playbackProbes
	playback         *playbackTracker
	// premeasureGate serializes one premeasure run (nightly or a single retry).
	premeasureGate sync.Mutex
	// clock drives the night scheduler; nil uses the system clock.
	clock scheduleTimerClock
	// lanes reports which background lanes the owner paused; nil means none.
	lanes LanePauseBackend
}

type streamCacheEntry struct {
	streams []map[string]any
	until   time.Time
}

type cachedFile struct {
	file managedFile
	at   time.Time
}

type cachedMediaTarget struct {
	target target
	at     time.Time
}

// target is one Stremio item: a movie, or one episode of a series.
type target struct {
	Kind    string // movie or series
	IMDb    string // IMDb id, or "tmdb:N" for a title TMDB has no IMDb link for
	Season  int
	Episode int
}
