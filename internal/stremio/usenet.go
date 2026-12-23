package stremio

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type releaseFact struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
	State  string   `json:"state"`
}
type usenetRelease struct {
	UploadKey  string        `json:"upload_key,omitempty"`
	Cached     bool          `json:"nzb_cached,omitempty"`
	Unreadable bool          `json:"recently_unreadable,omitempty"`
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Indexer    string        `json:"indexer"`
	Facts      []releaseFact `json:"facts"`
	Sources    int           `json:"-"`
	// lastResort is above 0 for a foreign dub or a 3D copy (lastResort*).
	lastResort int
}
type usenetResults struct {
	Releases  []usenetRelease  `json:"releases"`
	Providers []sourceProvider `json:"providers"`
}
type preparedStream struct {
	URL              string            `json:"url,omitempty"`
	Error            string            `json:"error,omitempty"`
	At               time.Time         `json:"at"`
	Target           *target           `json:"target,omitempty"`
	Choice           *storedChoiceInfo `json:"choice,omitempty"`
	FallbackAttempt  string            `json:"fallback_attempt,omitempty"`
	FallbackConsumed bool              `json:"fallback_consumed,omitempty"`
	FallbackSafe     bool              `json:"fallback_safe,omitempty"`
	// FallbackUnconfirmed is true only while this process knows the atomic
	// rename of a fallback reservation reached disk without a confirmed
	// directory sync. It is never serialized; a retry confirms the record
	// before the reserved provider may be used for retrieval.
	FallbackUnconfirmed bool `json:"-"`
	SkipBlock           bool `json:"skip_block,omitempty"`
	// Failure keeps what kind of failure Error was (failureDead and so on).
	Failure string `json:"failure,omitempty"`
	// Own means URL came from preparing this very upload. Otherwise it may be
	// another indexer's copy with the same name that was ready already.
	Own      bool `json:"own,omitempty"`
	deferred bool // the API refused a background request before any grab
	done     chan struct{}
}
type choiceInfo struct {
	uploadKey          string
	cached, unreadable bool
	forecast           streamForecast
	resolution         string // canonical resolution, measured facts before title
	media              string
	indexer            string
	title              string
	displayTitle       string
	evidence           string
	size               int64
	healthKey          string
	year               int
	target             target
	seasonPack         bool
	danishAudio        bool
	measured           bool
	// measuredPath is the file the measurement was read from.
	measuredPath string
	// needsDolbyVision: measured Dolby Vision without an HDR10 fallback.
	needsDolbyVision bool
	// lastResort: a foreign dub or a 3D copy, see lastResort().
	lastResort int
	// rank is the 1-based position of the card in the last stream list that
	// showed this release (0 = not shown). The automatic fallback after a dead
	// release follows the same order the viewer saw.
	rank   int
	listID string // first random choice token of this TV search
	seenAt time.Time
	// background: only a background search (pre-measuring) listed it.
	background bool
	// audio and subtitles are the measured languages, when measured.
	audio, subtitles []string
	// preferredPack: a season pack that goes before single episodes
	// (preferredPack, from all the release's facts).
	preferredPack bool
}

type recordEpochState struct {
	generation uint64
	readers    int
}

type recordReadToken struct {
	state *recordEpochState
	epoch uint64
}

type usenetService struct {
	a               *addon
	pre             prewarmState
	measures        measureState
	learning        streamLearning
	premeasured     premeasureStore
	reserve         premeasureReserve
	limited         map[string]providerLimit
	mu              sync.Mutex
	streams         map[string]*preparedStream
	fallbackPending map[string]chan struct{}
	recordRemoving  map[string]chan struct{}
	recordEpochs    map[string]*recordEpochState
	choices         map[string]choiceInfo
	preparedTitles  map[string]string
	preparedSizes   map[string]int64  // real file size by prepared path
	sizing          map[string]uint64 // in-flight measurement token by prepared path
	sizeToken       uint64            // next measurement token
	healthPath      string
	healthBackend   ReleaseHealthBackend
	healthWriter    *healthPersistQueue
	// The state-file writers below serialize snapshots captured under mu and
	// perform JSON encoding and disk I/O after mu is released.
	healthFileWriter   orderedFileWriter
	healthFileVersion  uint64
	healthRetrier      snapshotRetrier
	historyFileWriter  orderedFileWriter
	historyFileVersion uint64
	historyRetrier     snapshotRetrier
	recordFileWriter   orderedKeyedFileWriter
	recordFileVersion  uint64
	blocked            map[string]time.Time
	dead               map[string]time.Time
	probed             map[string]time.Time
	inflight           map[string]bool
	// incomplete holds targets (kind:id) whose last Media Manager search had
	// a provider still loading, e.g. OldBoys; their lists are cached briefly.
	incomplete map[string]bool
	client     *http.Client
	reports    map[target]sourceReport
	history    watchHistory
	lastPrune  time.Time
	rawMu      sync.Mutex
	rawCache   map[string]rawSearchEntry
	// exploreLeft is how many uploads without a Danish hint tonight's
	// premeasure run may still measure (premeasure_explore.go).
	exploreLeft atomic.Int32
	// exploreGroups holds the release groups with a good measured
	// Danish-audio record for this night's premeasure run.
	exploreGroups      map[string]bool
	exploreReliability map[string]int
	rawLoads           map[string]*rawSearchLoad
}
