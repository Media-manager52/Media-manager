package stremio

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/media-manager/media-manager/internal/stremio/internal/playback"
)

// The playback tracker watches every video answer the addon sends: who
// (viewer or shared profile link), what, from where, how far and how fast.
// It is the data behind Media Manager's live playback dashboard. A session
// is one viewer watching one stream; a player's many range requests for the
// same stream belong to one session. A session nobody has read for
// playbackEndAfter moves to the history, which is kept in the data folder.

// PlaybackSession is one viewer watching one stream.
type PlaybackSession struct {
	ViewerID          string     `json:"viewer_id,omitempty"`
	RecordID          string     `json:"record_id,omitempty"`
	ID                string     `json:"id"`
	Viewer            string     `json:"viewer"`
	Profile           string     `json:"profile"`
	Kind              string     `json:"kind"`
	Title             string     `json:"title"`
	Year              int        `json:"year,omitempty"`
	Season            int        `json:"season,omitempty"`
	Episode           int        `json:"episode,omitempty"`
	IMDb              string     `json:"imdb,omitempty"`
	Poster            string     `json:"poster,omitempty"`
	Release           string     `json:"release,omitempty"`
	Source            string     `json:"source"`
	Indexer           string     `json:"indexer,omitempty"`
	Quality           string     `json:"quality,omitempty"`
	SizeBytes         int64      `json:"size_bytes,omitempty"`
	PositionBytes     int64      `json:"position_bytes"`
	DurationSeconds   float64    `json:"duration_seconds,omitempty"`
	BytesSent         int64      `json:"bytes_sent"`
	BitsPerSecond     int64      `json:"bits_per_second"`
	PeakBitsPerSecond int64      `json:"peak_bits_per_second,omitempty"`
	TTFBMs            int64      `json:"ttfb_ms,omitempty"`
	State             string     `json:"state"`
	FailureCode       string     `json:"failure_code,omitempty"`
	Device            string     `json:"device,omitempty"`
	Address           string     `json:"address,omitempty"`
	StartedAt         time.Time  `json:"started_at"`
	LastActivity      time.Time  `json:"last_activity"`
	EndedAt           *time.Time `json:"ended_at,omitempty"`
}

// playbackInfo describes what a media path plays.
type playbackInfo struct {
	Kind, Title, IMDb, Poster, Release, Source, Indexer, Quality string
	Year, Season, Episode                                        int
	SizeBytes                                                    int64
	DurationSeconds                                              float64
}

const (
	playbackPlayingGrace      = playback.PlayingGrace
	playbackDisconnectedGrace = playback.DisconnectedGrace
	// How often a running stream looks for an earlier, finished watch of the
	// same person to move to the history.
	playbackRetireCheckEvery   = 10 * time.Second
	playbackEOFEndAfter        = 90 * time.Second
	playbackEndAfter           = 4 * time.Minute
	playbackHistoryMergeWindow = 3 * time.Hour
	playbackHistoryMax         = 2000
	playbackHistoryKeep        = 90 * 24 * time.Hour
	playbackHistoryLoadRetry   = 5 * time.Second
	playbackRateWindow         = 45 * time.Second
	// Players read a few kilobytes to look at a file before they play it;
	// such a look is not a session.
	playbackMinimumBytes = playback.MinimumBytes
)

type historyLoadFlight struct {
	done     chan struct{}
	sessions []PlaybackSession
	err      error
}

type terminatedOwner struct {
	id, name string
}

func (owner terminatedOwner) matches(viewer Viewer) bool {
	if owner.id != "" || viewer.ID != "" {
		return owner.id != "" && owner.id == viewer.ID
	}
	return strings.EqualFold(owner.name, viewer.Name)
}

// playbackTransferOutcome lets the HTTP writer tell admit's final report
// whether the response body was fully delivered even if the client closed the
// connection immediately afterwards.
type playbackTransferOutcome struct {
	completed bool
	// disconnected: a write failed because the player had closed the
	// connection (playerClosed).
	disconnected bool
}

type playbackTransferOutcomeKey struct{}

type liveSession struct {
	PlaybackSession
	tailStart, tailEnd int64
	open               int
	// clientClosedAt is set when the player canceled its HTTP request instead
	// of completing the range. Burst-buffering players complete their range and
	// keep the normal grace; a closed connection is a much clearer sign that
	// the app stopped, paused or sought.
	clientClosedAt time.Time
	samples        []playback.Sample
	burstStartAt   time.Time
	burstStartSent int64
}

func (s *liveSession) isMessage() bool { return s != nil && s.Kind == playbackKindMessage }

type playbackTracker struct {
	path           string
	now            func() time.Time
	backend        PlaybackBackend
	refusals       StreamLimitRefusalBackend
	writer         *playbackPersistQueue
	shieldDisabled atomic.Bool
	shield         playbackShieldGate

	mu              sync.Mutex
	sessions        map[string]*liveSession
	history         []PlaybackSession
	cancels         map[string]map[uint64]context.CancelFunc
	nextCancelID    uint64
	terminatedUntil map[string]time.Time
	// terminatedOwners remembers who owned a recently stopped session so a
	// repeated stop from the same personal link is idempotent.
	terminatedOwners map[string]terminatedOwner
	idleWait         chan struct{}
	loaded           bool
	loadErr          error
	loadRetryAt      time.Time
	dirty            bool
	sharing          sharingState
	// historyVersion is guarded by mu; historyWriter serializes file writes
	// captured under mu and writes them outside the lock.
	historyVersion uint64
	historyWriter  orderedFileWriter
	historyRetrier snapshotRetrier
	clearGate      chan struct{}
	clearGateOnce  sync.Once

	historyLoadMu             sync.Mutex
	historyLoad               *historyLoadFlight
	historyWriteMu            sync.Mutex
	historyWriteActive        bool
	historyWriteActiveVersion uint64
	historyWritePending       *historyWrite
	historyWriteResultVersion uint64
	historyWriteResultErr     error
	historyWriteChange        chan struct{}

	videoMu        sync.Mutex
	videos         map[string][]byte
	messageVideoFn messageVideoFactory
}

func newPlaybackTracker(path string) *playbackTracker {
	tracker := &playbackTracker{
		path:     path,
		now:      time.Now,
		sessions: map[string]*liveSession{},
	}
	tracker.shieldDisabled.Store(strings.EqualFold(getenv("PLAYBACK_SHIELD"), "off"))
	tracker.shield = newTrackerShield(tracker)
	return tracker
}
