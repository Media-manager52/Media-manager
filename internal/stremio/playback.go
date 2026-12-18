package stremio

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
	playbackPlayingGrace = 50 * time.Second
	// playbackDisconnectedGrace keeps a playback whose HTTP request was
	// canceled (app stopped, paused, sought or a network drop) briefly in the
	// active view so a quick seek does not flicker the card; after it the
	// session is no longer shown as live, while the tracker keeps its ordinary
	// history and admission retention.
	playbackDisconnectedGrace = 3 * time.Second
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
	playbackMinimumBytes = 1 << 20
)

type historyLoadFlight struct {
	done     chan struct{}
	sessions []PlaybackSession
	err      error
}

type rateSample struct {
	at    time.Time
	bytes int64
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
	samples        []rateSample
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

func readHistorySessions(path string) ([]PlaybackSession, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var file struct {
		Sessions []PlaybackSession `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	return file.Sessions, nil
}

func (tracker *playbackTracker) applyLoadedHistoryLocked(sessions []PlaybackSession) {
	if len(tracker.history) > 0 {
		// Sessions that finished while the snapshot could not be read must
		// survive recovery instead of being replaced by the older file.
		pending := tracker.history
		tracker.history = sessions
		for i := len(pending) - 1; i >= 0; i-- {
			tracker.recordHistoryLocked(pending[i])
		}
		tracker.dirty = true
	} else {
		tracker.history = sessions
	}
	tracker.loaded = true
	tracker.loadErr = nil
	tracker.loadRetryAt = time.Time{}
}

func (tracker *playbackTracker) loadLocked() error {
	if tracker.loaded {
		return nil
	}
	if tracker.loadErr != nil && tracker.now().Before(tracker.loadRetryAt) {
		return tracker.loadErr
	}
	if tracker.path == "" {
		tracker.loaded = true
		tracker.loadErr = nil
		tracker.loadRetryAt = time.Time{}
		return nil
	}
	sessions, err := readHistorySessions(tracker.path)
	if err != nil {
		tracker.loadErr = err
		tracker.loadRetryAt = tracker.now().Add(playbackHistoryLoadRetry)
		return err
	}
	tracker.applyLoadedHistoryLocked(sessions)
	return nil
}

// loadHistoryForClear bounds the initial file read by ctx while keeping the
// tracker lock free for unrelated playback operations during slow I/O.
func (tracker *playbackTracker) lockContext(ctx context.Context) bool {
	if err := ctx.Err(); err != nil {
		return false
	}
	if tracker.mu.TryLock() {
		return true
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
			if tracker.mu.TryLock() {
				return true
			}
		}
	}
}

func (tracker *playbackTracker) loadHistoryForClear(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !tracker.lockContext(ctx) {
		return ctx.Err()
	}
	if tracker.loaded {
		tracker.mu.Unlock()
		return nil
	}
	if tracker.path == "" {
		tracker.loaded = true
		tracker.loadErr = nil
		tracker.loadRetryAt = time.Time{}
		tracker.mu.Unlock()
		return nil
	}
	path := tracker.path
	tracker.mu.Unlock()
	tracker.historyLoadMu.Lock()
	flight := tracker.historyLoad
	if flight == nil {
		flight = &historyLoadFlight{done: make(chan struct{})}
		tracker.historyLoad = flight
		go func() {
			sessions, err := readHistorySessions(path)
			flight.sessions = sessions
			flight.err = err
			close(flight.done)
		}()
	}
	tracker.historyLoadMu.Unlock()
	select {
	case <-flight.done:
		tracker.historyLoadMu.Lock()
		if tracker.historyLoad == flight {
			tracker.historyLoad = nil
		}
		tracker.historyLoadMu.Unlock()
		if !tracker.lockContext(ctx) {
			return ctx.Err()
		}
		if tracker.loaded {
			tracker.mu.Unlock()
			return nil
		}
		if flight.err != nil {
			tracker.loadErr = flight.err
			tracker.loadRetryAt = tracker.now().Add(playbackHistoryLoadRetry)
			tracker.mu.Unlock()
			return flight.err
		}
		tracker.applyLoadedHistoryLocked(flight.sessions)
		tracker.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (tracker *playbackTracker) lockClearGate(ctx context.Context) (chan struct{}, bool) {
	tracker.clearGateOnce.Do(func() {
		tracker.clearGate = make(chan struct{}, 1)
	})
	gate := tracker.clearGate
	select {
	case gate <- struct{}{}:
		return gate, true
	case <-ctx.Done():
		return nil, false
	}
}

// session returns a copy of the live session for key.
func (tracker *playbackTracker) session(key string) (PlaybackSession, bool) {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	session, ok := tracker.sessions[key]
	if !ok {
		return PlaybackSession{}, false
	}
	return session.PlaybackSession, true
}

// known reports whether an active, titled live session already tracks key.
func (tracker *playbackTracker) known(key string) bool {
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(tracker.now())
	session, ok := tracker.sessions[key]
	known := ok && session.Title != ""
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	return known
}

func fillPlaybackInfoFromSession(info playbackInfo, prev PlaybackSession) playbackInfo {
	if info.Kind == "" {
		info.Kind = prev.Kind
	}
	if info.Title == "" {
		info.Title = prev.Title
	}
	if info.Year == 0 {
		info.Year = prev.Year
	}
	if info.Season == 0 {
		info.Season = prev.Season
	}
	if info.Episode == 0 {
		info.Episode = prev.Episode
	}
	if info.IMDb == "" {
		info.IMDb = prev.IMDb
	}
	if info.Poster == "" {
		info.Poster = prev.Poster
	}
	if info.Release == "" {
		info.Release = prev.Release
	}
	if info.Source == "" {
		info.Source = prev.Source
	}
	if info.Indexer == "" {
		info.Indexer = prev.Indexer
	}
	if info.Quality == "" {
		info.Quality = prev.Quality
	}
	if info.SizeBytes == 0 {
		info.SizeBytes = prev.SizeBytes
	}
	if info.DurationSeconds == 0 {
		info.DurationSeconds = prev.DurationSeconds
	}
	return info
}

// begin notes one video request; the returned function records the bytes it
// sent and must be called once more, with done=true, when it ends.
// admit makes cooldown, capacity, cancel registration and session creation
// one atomic decision. Description lookup and all network writes stay outside mu.
func (tracker *playbackTracker) admit(key string, viewer requestViewer, info playbackInfo, r *http.Request, rangeStart int64, stop context.CancelFunc) (func(int64, bool), int) {
	now := tracker.now()
	requestCtx := r.Context()
	tracker.mu.Lock()
	tracker.loadLocked()
	prev := tracker.sessions[key]
	write := tracker.expireLocked(now)
	status := 0
	if now.Before(tracker.terminatedUntil[key]) {
		status = http.StatusGone
	} else if !tracker.allowsLocked(now, viewer, key, info, r) {
		status = http.StatusTooManyRequests
	}
	if status != 0 {
		tracker.mu.Unlock()
		tracker.writeHistory(write)
		if status == http.StatusTooManyRequests {
			tracker.recordLimitRefusal(viewer)
		}
		return nil, status
	}
	unregister := tracker.registerCancelLocked(key, stop)
	session := tracker.sessions[key]
	if session == nil {
		if info.Title == "" {
			if prev != nil && prev.Title != "" {
				info = fillPlaybackInfoFromSession(info, prev.PlaybackSession)
			} else {
				for _, past := range tracker.history {
					if past.ID == key && past.Title != "" {
						info = fillPlaybackInfoFromSession(info, past)
						break
					}
				}
			}
		}
		session = &liveSession{PlaybackSession: PlaybackSession{
			ID: key, ViewerID: viewer.ID, Viewer: viewer.Name, Profile: viewer.Profile, Kind: info.Kind, Title: info.Title, Year: info.Year,
			Season: info.Season, Episode: info.Episode, IMDb: info.IMDb, Poster: info.Poster, Release: info.Release,
			Source: info.Source, Indexer: info.Indexer, Quality: info.Quality, SizeBytes: info.SizeBytes, DurationSeconds: info.DurationSeconds,
			StartedAt: now,
		}, burstStartAt: now}
		tracker.sessions[key] = session
	} else {
		if session.Title == "" && info.Title != "" {
			filled := fillPlaybackInfoFromSession(info, session.PlaybackSession)
			session.Kind, session.Title, session.Year = filled.Kind, filled.Title, filled.Year
			session.Season, session.Episode, session.IMDb = filled.Season, filled.Episode, filled.IMDb
			session.Poster, session.Release, session.Source, session.Indexer = filled.Poster, filled.Release, filled.Source, filled.Indexer
			session.Quality, session.DurationSeconds = filled.Quality, filled.DurationSeconds
			if session.SizeBytes == 0 {
				session.SizeBytes = filled.SizeBytes
			}
		}
		if len(session.samples) == 0 || now.Sub(session.samples[len(session.samples)-1].at) > playbackRateWindow {
			session.burstStartAt = now
			session.burstStartSent = session.BytesSent
		}
	}
	session.open++
	session.LastActivity = now
	session.Device, session.Address = deviceName(r.UserAgent()), clientAddress(r)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	var reported int64
	var retireCheckedAt time.Time
	return func(sent int64, done bool) {
		tracker.mu.Lock()
		if done {
			unregister()
		}
		if tracker.sessions[key] != session {
			tracker.mu.Unlock()
			return
		}
		delta := sent - reported
		reported = sent
		at := tracker.now()
		session.BytesSent += delta
		var retired historyWrite
		if delta > 0 {
			session.clientClosedAt = time.Time{}
			session.LastActivity = at
			session.notePosition(rangeStart, sent)
			session.samples = append(session.samples, rateSample{at: at, bytes: session.BytesSent})
			cut := 0
			for cut < len(session.samples)-1 && at.Sub(session.samples[cut].at) > playbackRateWindow {
				cut++
			}
			if cut > 0 {
				remaining := len(session.samples) - cut
				copy(session.samples, session.samples[cut:])
				session.samples = session.samples[:remaining]
			}
			if bps := sessionBitrate(session, at); bps > session.PeakBitsPerSecond {
				session.PeakBitsPerSecond = bps
			}
			tracker.observeSharingLocked(at)
			if session.BytesSent >= playbackMinimumBytes && (retireCheckedAt.IsZero() || at.Sub(retireCheckedAt) >= playbackRetireCheckEvery) {
				retireCheckedAt = at
				retired = tracker.retireSupersededLocked(key, session)
			}
		}
		if done {
			session.open--
			if session.open == 0 {
				completed := false
				if outcome, ok := requestCtx.Value(playbackTransferOutcomeKey{}).(*playbackTransferOutcome); ok && outcome != nil {
					completed = outcome.completed
				}
				canceled := requestCtx != nil && requestCtx.Err() != nil
				if completed && sent > 0 {
					// A completed finite range stays a normal burst-buffered
					// session even if the player closes the socket at once.
					session.clientClosedAt = time.Time{}
				} else if canceled && sent > 0 {
					// The player closed/canceled an incomplete range after
					// transferring media. Keep any earlier disconnect time so
					// a failed zero-byte retry cannot extend the grace.
					if session.clientClosedAt.IsZero() {
						session.clientClosedAt = at
					}
				}
				// Zero-byte failures/cancellations preserve the previous state.
			}
			tracker.notifyIdleLocked(at)
		}
		tracker.mu.Unlock()
		tracker.writeHistory(retired)
	}, 0
}

// noteTTFB records time-to-first-byte (ms) on the first video byte written for
// a session so Stream Doctor can diagnose startup latency.
func (tracker *playbackTracker) noteTTFB(key string, ttfbMs int64) {
	if tracker == nil || ttfbMs <= 0 {
		return
	}
	tracker.mu.Lock()
	if session := tracker.sessions[key]; session != nil && session.TTFBMs == 0 {
		session.TTFBMs = ttfbMs
	}
	tracker.mu.Unlock()
}

// noteFileSize updates a session's real byte length once the HTTP response
// reveals the actual file size on the mount (fixing progress and next-episode
// prewarming for season packs where choice.size is the entire pack).
func (tracker *playbackTracker) noteFileSize(key string, total int64) {
	if tracker == nil || total <= 0 {
		return
	}
	tracker.mu.Lock()
	if session := tracker.sessions[key]; session != nil {
		if session.SizeBytes != total {
			session.tailStart, session.tailEnd = 0, 0
			session.PositionBytes = min(session.PositionBytes, total)
		}
		session.SizeBytes = total
	}
	tracker.mu.Unlock()
}

// retireSupersededLocked ends any earlier closed (open == 0) session from the
// same person and address when they watch a different title or episode, so
// switching episodes never leaves a ghost paused card behind. Another title
// read within playbackPlayingGrace is left alone: burst-buffering players
// close their connection between chunks, so it may still be playing on a
// second screen of the same household.
func (tracker *playbackTracker) retireSupersededLocked(key string, current *liveSession) historyWrite {
	currentWatch := playbackWatchKey(current.PlaybackSession)
	var retired []PlaybackSession
	for otherKey, other := range tracker.sessions {
		if otherKey == key || other.open > 0 || other.isMessage() {
			continue
		}
		if other.Profile != current.Profile || !other.belongsTo(current.ViewerID, current.Viewer) || other.Address != current.Address {
			continue
		}
		if current.Viewer == "" && other.Device != "" && current.Device != "" && other.Device != current.Device {
			continue
		}
		if playbackWatchKey(other.PlaybackSession) == currentWatch {
			continue
		}
		// The next episode of the same show replaces the previous one at once;
		// another title may still be playing on a second screen.
		nextEpisode := sameShow(other.PlaybackSession, current.PlaybackSession)
		if !nextEpisode && current.LastActivity.Sub(other.LastActivity) < playbackPlayingGrace {
			continue
		}
		if !other.LastActivity.Before(current.LastActivity) {
			continue
		}
		delete(tracker.sessions, otherKey)
		if other.BytesSent < playbackMinimumBytes {
			continue
		}
		ended := other.LastActivity
		finished := other.PlaybackSession
		finished.EndedAt, finished.State, finished.BitsPerSecond = &ended, "stopped", 0
		retired = append(retired, finished)
	}
	if len(retired) > 0 {
		sortFinishedSessions(retired)
		for _, finished := range retired {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
		return tracker.queueHistoryLocked(current.LastActivity)
	}
	return historyWrite{}
}
