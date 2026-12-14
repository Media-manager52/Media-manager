package stremio

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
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
	ID              string     `json:"id"`
	Viewer          string     `json:"viewer"`
	Profile         string     `json:"profile"`
	Kind            string     `json:"kind"`
	Title           string     `json:"title"`
	Year            int        `json:"year,omitempty"`
	Season          int        `json:"season,omitempty"`
	Episode         int        `json:"episode,omitempty"`
	IMDb            string     `json:"imdb,omitempty"`
	Poster          string     `json:"poster,omitempty"`
	Release         string     `json:"release,omitempty"`
	Source          string     `json:"source"`
	Quality         string     `json:"quality,omitempty"`
	SizeBytes       int64      `json:"size_bytes,omitempty"`
	PositionBytes   int64      `json:"position_bytes"`
	DurationSeconds float64    `json:"duration_seconds,omitempty"`
	BytesSent       int64      `json:"bytes_sent"`
	BitsPerSecond   int64      `json:"bits_per_second"`
	State           string     `json:"state"`
	Device          string     `json:"device,omitempty"`
	Address         string     `json:"address,omitempty"`
	StartedAt       time.Time  `json:"started_at"`
	LastActivity    time.Time  `json:"last_activity"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
}

// playbackInfo describes what a media path plays.
type playbackInfo struct {
	Kind, Title, IMDb, Poster, Release, Source, Quality string
	Year, Season, Episode                               int
	SizeBytes                                           int64
	DurationSeconds                                     float64
}

const (
	playbackPlayingGrace = 50 * time.Second
	// How often a running stream looks for an earlier, finished watch of the
	// same person to move to the history.
	playbackRetireCheckEvery   = 10 * time.Second
	playbackEOFEndAfter        = 90 * time.Second
	playbackEndAfter           = 4 * time.Minute
	playbackHistoryMergeWindow = 3 * time.Hour
	playbackHistoryMax         = 2000
	playbackHistoryKeep        = 90 * 24 * time.Hour
	playbackRateWindow         = 45 * time.Second
	// Players read a few kilobytes to look at a file before they play it;
	// such a look is not a session.
	playbackMinimumBytes = 1 << 20
)

type rateSample struct {
	at    time.Time
	bytes int64
}

type liveSession struct {
	PlaybackSession
	tailStart, tailEnd int64
	open               int
	samples            []rateSample
	burstStartAt       time.Time
	burstStartSent     int64
}

type playbackTracker struct {
	path string
	now  func() time.Time

	mu       sync.Mutex
	sessions map[string]*liveSession
	history  []PlaybackSession
	loaded   bool
	dirty    bool
}

func newPlaybackTracker(path string) *playbackTracker {
	return &playbackTracker{path: path, now: time.Now, sessions: map[string]*liveSession{}}
}

func (tracker *playbackTracker) loadLocked() {
	if tracker.loaded {
		return
	}
	tracker.loaded = true
	if tracker.path == "" {
		return
	}
	raw, err := os.ReadFile(tracker.path)
	if err != nil {
		return
	}
	var file struct {
		Sessions []PlaybackSession `json:"sessions"`
	}
	if json.Unmarshal(raw, &file) == nil {
		tracker.history = file.Sessions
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
	defer tracker.mu.Unlock()
	tracker.loadLocked()
	tracker.expireLocked(tracker.now())
	session, ok := tracker.sessions[key]
	return ok && session.Title != ""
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
func (tracker *playbackTracker) begin(key string, viewer requestViewer, info playbackInfo, r *http.Request, rangeStart int64) func(sent int64, done bool) {
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	prev := tracker.sessions[key]
	tracker.expireLocked(now)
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
			ID: key, Viewer: viewer.Name, Profile: viewer.Profile, Kind: info.Kind, Title: info.Title, Year: info.Year,
			Season: info.Season, Episode: info.Episode, IMDb: info.IMDb, Poster: info.Poster, Release: info.Release,
			Source: info.Source, Quality: info.Quality, SizeBytes: info.SizeBytes, DurationSeconds: info.DurationSeconds,
			StartedAt: now,
		}, burstStartAt: now}
		tracker.sessions[key] = session
	} else {
		if session.Title == "" && info.Title != "" {
			filled := fillPlaybackInfoFromSession(info, session.PlaybackSession)
			session.Kind, session.Title, session.Year = filled.Kind, filled.Title, filled.Year
			session.Season, session.Episode, session.IMDb = filled.Season, filled.Episode, filled.IMDb
			session.Poster, session.Release, session.Source = filled.Poster, filled.Release, filled.Source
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
	var reported int64
	var retireCheckedAt time.Time
	return func(sent int64, done bool) {
		tracker.mu.Lock()
		defer tracker.mu.Unlock()
		delta := sent - reported
		reported = sent
		at := tracker.now()
		session.BytesSent += delta
		if delta > 0 {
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
			if session.BytesSent >= playbackMinimumBytes && (retireCheckedAt.IsZero() || at.Sub(retireCheckedAt) >= playbackRetireCheckEvery) {
				retireCheckedAt = at
				tracker.retireSupersededLocked(key, session)
			}
		}
		if done {
			session.open--
		}
	}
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
func (tracker *playbackTracker) retireSupersededLocked(key string, current *liveSession) {
	currentWatch := playbackWatchKey(current.PlaybackSession)
	var retired []PlaybackSession
	for otherKey, other := range tracker.sessions {
		if otherKey == key || other.open > 0 {
			continue
		}
		if other.Profile != current.Profile || other.Viewer != current.Viewer || other.Address != current.Address {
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
		tracker.pruneAndSaveHistoryLocked(current.LastActivity)
	}
}

// sameShow reports two episodes of one series: the same IMDb (or tmdb:) id,
// or the same title when neither has one. Films never match: TMDB film and
// series ids are separate number ranges.
func sameShow(a, b PlaybackSession) bool {
	if a.Kind != "series" || b.Kind != "series" {
		return false
	}
	if a.IMDb != "" || b.IMDb != "" {
		return a.IMDb == b.IMDb
	}
	return a.Title != "" && strings.EqualFold(a.Title, b.Title)
}

// playbackGroupKey identifies one person watching one title (or episode) from
// one address, independent of which release choice or stream path was opened.
type playbackGroupKey struct {
	viewer  string
	profile string
	address string
	kind    string
	imdb    string
	title   string
	season  int
	episode int
}

func playbackWatchKey(session PlaybackSession) playbackGroupKey {
	key := playbackGroupKey{
		viewer:  session.Viewer,
		profile: session.Profile,
		address: session.Address,
		kind:    session.Kind,
		season:  session.Season,
		episode: session.Episode,
	}
	if session.IMDb != "" {
		key.imdb = session.IMDb
	} else {
		key.title = session.Title
	}
	return key
}

func sessionEnd(session PlaybackSession) time.Time {
	if session.EndedAt != nil {
		return *session.EndedAt
	}
	return session.LastActivity
}

func sessionsWithinMergeWindow(a, b PlaybackSession, window time.Duration) bool {
	aEnd, bEnd := sessionEnd(a), sessionEnd(b)
	return b.StartedAt.Sub(aEnd) < window && a.StartedAt.Sub(bEnd) < window
}

func sortFinishedSessions(sessions []PlaybackSession) {
	sort.Slice(sessions, func(i, j int) bool {
		endI, endJ := sessionEnd(sessions[i]), sessionEnd(sessions[j])
		if !endI.Equal(endJ) {
			return endI.Before(endJ)
		}
		if !sessions[i].StartedAt.Equal(sessions[j].StartedAt) {
			return sessions[i].StartedAt.Before(sessions[j].StartedAt)
		}
		return sessions[i].ID < sessions[j].ID
	})
}

// mergeHistorySessions combines two finished sessions of the same watch into
// one history row: earliest StartedAt, latest EndedAt/LastActivity, the later
// session's PositionBytes/Release/Quality (and matching SizeBytes/Source/Device),
// and summed BytesSent.
func mergeHistorySessions(existing, incoming PlaybackSession) PlaybackSession {
	existingEnd, incomingEnd := sessionEnd(existing), sessionEnd(incoming)
	later, earlier := existing, incoming
	if incomingEnd.After(existingEnd) ||
		(incomingEnd.Equal(existingEnd) && !incoming.StartedAt.Before(existing.StartedAt)) {
		later, earlier = incoming, existing
	}

	merged := later
	if !earlier.StartedAt.IsZero() && (merged.StartedAt.IsZero() || earlier.StartedAt.Before(merged.StartedAt)) {
		merged.StartedAt = earlier.StartedAt
	}
	if earlier.LastActivity.After(merged.LastActivity) {
		merged.LastActivity = earlier.LastActivity
	}
	latestEnd := existingEnd
	if incomingEnd.After(latestEnd) {
		latestEnd = incomingEnd
	}
	endCopy := latestEnd
	merged.EndedAt = &endCopy
	merged.BytesSent = existing.BytesSent + incoming.BytesSent
	merged.State = "stopped"
	merged.BitsPerSecond = 0
	if merged.Title == "" {
		merged.Title = earlier.Title
	}
	if merged.Year == 0 {
		merged.Year = earlier.Year
	}
	if merged.Poster == "" {
		merged.Poster = earlier.Poster
	}
	if merged.DurationSeconds == 0 {
		merged.DurationSeconds = earlier.DurationSeconds
	}
	return merged
}

// recordHistoryLocked appends finished to history, or merges it into the
// newest existing history row for the same watch when they overlap or are less
// than playbackHistoryMergeWindow apart.
func (tracker *playbackTracker) recordHistoryLocked(finished PlaybackSession) {
	key := playbackWatchKey(finished)
	bestIdx := -1
	var bestEnd time.Time
	for i, existing := range tracker.history {
		if playbackWatchKey(existing) != key {
			continue
		}
		end := sessionEnd(existing)
		if bestIdx < 0 || end.After(bestEnd) {
			bestIdx = i
			bestEnd = end
		}
	}
	if bestIdx >= 0 && sessionsWithinMergeWindow(tracker.history[bestIdx], finished, playbackHistoryMergeWindow) {
		tracker.history[bestIdx] = mergeHistorySessions(tracker.history[bestIdx], finished)
		return
	}
	tracker.history = append([]PlaybackSession{finished}, tracker.history...)
}

func (tracker *playbackTracker) pruneAndSaveHistoryLocked(now time.Time) {
	if !tracker.dirty {
		return
	}
	keep := tracker.history[:0]
	for _, session := range tracker.history {
		if now.Sub(session.StartedAt) <= playbackHistoryKeep && len(keep) < playbackHistoryMax {
			keep = append(keep, session)
		}
	}
	tracker.history = keep
	tracker.saveLocked()
}

// expireLocked moves sessions nobody read for playbackEndAfter (or
// playbackEOFEndAfter once end credits are reached) to the history; short
// looks at a file are dropped.
func (tracker *playbackTracker) expireLocked(now time.Time) {
	var expired []PlaybackSession
	for key, session := range tracker.sessions {
		if session.open > 0 {
			continue
		}
		limit := playbackEndAfter
		if session.SizeBytes >= 16<<20 && session.PositionBytes >= session.SizeBytes*94/100 {
			limit = playbackEOFEndAfter
		}
		if now.Sub(session.LastActivity) < limit {
			continue
		}
		delete(tracker.sessions, key)
		if session.BytesSent < playbackMinimumBytes {
			continue
		}
		ended := session.LastActivity
		finished := session.PlaybackSession
		finished.EndedAt, finished.State, finished.BitsPerSecond = &ended, "stopped", 0
		expired = append(expired, finished)
	}
	if len(expired) > 0 {
		sortFinishedSessions(expired)
		for _, finished := range expired {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
	}
	tracker.pruneAndSaveHistoryLocked(now)
}

// renameViewer moves a person's live and finished playback to their new
// name, so a renamed person keeps one history. It returns how many history
// rows changed.
func (tracker *playbackTracker) renameViewer(oldName, newName string) int {
	oldName = strings.TrimSpace(oldName)
	if tracker == nil || oldName == "" || newName == "" {
		return 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.loadLocked()
	changed := 0
	for i := range tracker.history {
		if strings.EqualFold(tracker.history[i].Viewer, oldName) && tracker.history[i].Viewer != newName {
			tracker.history[i].Viewer = newName
			changed++
		}
	}
	for _, session := range tracker.sessions {
		if strings.EqualFold(session.Viewer, oldName) {
			session.Viewer = newName
		}
	}
	if changed > 0 {
		tracker.dirty = true
		tracker.pruneAndSaveHistoryLocked(now)
	}
	return changed
}

// clearSharedHistory deletes finished history entries recorded on a shared
// profile link (Viewer == "") and returns the number of removed entries.
func (tracker *playbackTracker) clearSharedHistory() int {
	if tracker == nil {
		return 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.loadLocked()
	kept := make([]PlaybackSession, 0, len(tracker.history))
	removed := 0
	for _, session := range tracker.history {
		if session.Viewer == "" {
			removed++
			continue
		}
		kept = append(kept, session)
	}
	if removed > 0 {
		tracker.history = kept
		tracker.dirty = true
		tracker.pruneAndSaveHistoryLocked(now)
	}
	return removed
}

func (tracker *playbackTracker) saveLocked() {
	tracker.dirty = false
	if tracker.path == "" {
		return
	}
	raw, err := json.Marshal(struct {
		Sessions []PlaybackSession `json:"sessions"`
	}{tracker.history})
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(tracker.path), 0o755)
	temporary := tracker.path + ".tmp"
	if os.WriteFile(temporary, raw, 0o600) == nil {
		_ = os.Rename(temporary, tracker.path)
	}
}

// Flush writes any active or recently finished sessions meeting the minimum
// threshold to the history file so a graceful restart does not lose them.
func (tracker *playbackTracker) flush() {
	if tracker == nil {
		return
	}
	now := tracker.now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.loadLocked()
	var finishedList []PlaybackSession
	for key, session := range tracker.sessions {
		delete(tracker.sessions, key)
		if session.BytesSent < playbackMinimumBytes {
			continue
		}
		ended := session.LastActivity
		finished := session.PlaybackSession
		finished.EndedAt, finished.State, finished.BitsPerSecond = &ended, "stopped", 0
		finishedList = append(finishedList, finished)
	}
	if len(finishedList) > 0 {
		sortFinishedSessions(finishedList)
		for _, finished := range finishedList {
			tracker.recordHistoryLocked(finished)
		}
		tracker.dirty = true
	}
	tracker.pruneAndSaveHistoryLocked(now)
}

func moreActiveLiveSession(a, b PlaybackSession) bool {
	if !a.LastActivity.Equal(b.LastActivity) {
		return a.LastActivity.After(b.LastActivity)
	}
	if (a.State == "playing") != (b.State == "playing") {
		return a.State == "playing"
	}
	if !a.StartedAt.Equal(b.StartedAt) {
		return a.StartedAt.After(b.StartedAt)
	}
	return a.ID > b.ID
}

type liveCandidate struct {
	PlaybackSession
	open bool
}

// mergeLiveGroup collapses concurrent streams for the same watch into one card:
// the most recently active stream provides ID, Release, Quality, PositionBytes,
// SizeBytes, Source, Device, and LastActivity; StartedAt is the earliest start
// across the group so the card reflects when the watch began (matching merged
// history rows); State is "playing" if any member is playing; BytesSent is
// summed across all members; BitsPerSecond sums open transfers when any socket
// is currently open, or uses the smoothed buffer bitrate otherwise.
func mergeLiveGroup(members []liveCandidate) PlaybackSession {
	base := members[0].PlaybackSession
	for _, m := range members[1:] {
		if moreActiveLiveSession(m.PlaybackSession, base) {
			base = m.PlaybackSession
		}
	}
	anyOpenPlaying := false
	for _, m := range members {
		if m.open && m.State == "playing" {
			anyOpenPlaying = true
			break
		}
	}
	merged := base
	merged.BytesSent = 0
	merged.BitsPerSecond = 0
	for _, m := range members {
		if !m.StartedAt.IsZero() && (merged.StartedAt.IsZero() || m.StartedAt.Before(merged.StartedAt)) {
			merged.StartedAt = m.StartedAt
		}
		if m.State == "playing" {
			merged.State = "playing"
		}
		merged.BytesSent += m.BytesSent
		if m.State == "playing" && (!anyOpenPlaying || m.open) {
			merged.BitsPerSecond += m.BitsPerSecond
		}
	}
	return merged
}

func mergeLiveSessions(views []liveCandidate) []PlaybackSession {
	if len(views) == 0 {
		return nil
	}
	if len(views) == 1 {
		return []PlaybackSession{views[0].PlaybackSession}
	}
	order := make([]playbackGroupKey, 0, len(views))
	groups := make(map[playbackGroupKey][]liveCandidate, len(views))
	for _, view := range views {
		key := playbackWatchKey(view.PlaybackSession)
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], view)
	}
	merged := make([]PlaybackSession, 0, len(order))
	for _, key := range order {
		merged = append(merged, mergeLiveGroup(groups[key]))
	}
	return merged
}

func sessionBitrate(session *liveSession, now time.Time) int64 {
	if len(session.samples) == 0 {
		return 0
	}
	last := session.samples[len(session.samples)-1]
	if session.open > 0 {
		if len(session.samples) > 1 {
			first := session.samples[0]
			if seconds := last.at.Sub(first.at).Seconds(); seconds > 0 && last.bytes > first.bytes {
				return int64(float64(last.bytes-first.bytes) * 8 / seconds)
			}
		}
		delta := last.bytes - session.burstStartSent
		seconds := max(last.at.Sub(session.burstStartAt).Seconds(), now.Sub(session.burstStartAt).Seconds())
		if delta > 0 && seconds > 0 {
			return int64(float64(delta) * 8 / max(seconds, 1))
		}
		return 0
	}
	startAt, startBytes := session.burstStartAt, session.burstStartSent
	if len(session.samples) > 1 && session.samples[0].bytes < last.bytes && (startAt.IsZero() || session.samples[0].at.Before(startAt)) {
		startAt, startBytes = session.samples[0].at, session.samples[0].bytes
	}
	delta := last.bytes - startBytes
	if delta <= 0 || startAt.IsZero() {
		return 0
	}
	seconds := max(now.Sub(startAt).Seconds(), 1)
	return int64(float64(delta) * 8 / seconds)
}

// Playback returns the live sessions, newest first, and the history. Live
// streams belonging to the same person watching the same title from the same
// address are merged into one card using the earliest StartedAt of the group.
func (tracker *playbackTracker) snapshot() (live []PlaybackSession, history []PlaybackSession) {
	return tracker.snapshotFor(false)
}

func (tracker *playbackTracker) snapshotFor(liveOnly bool) (live, history []PlaybackSession) {
	now := tracker.now()
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.loadLocked()
	tracker.expireLocked(now)
	var candidates []liveCandidate
	for _, session := range tracker.sessions {
		if session.BytesSent == 0 || (session.BytesSent < playbackMinimumBytes && session.open == 0) {
			continue
		}
		view := session.PlaybackSession
		idle := now.Sub(session.LastActivity)
		nearEOF := session.SizeBytes >= 16<<20 && session.PositionBytes >= session.SizeBytes*96/100
		view.State = "paused"
		if session.open > 0 && idle < playbackPlayingGrace {
			view.State = "playing"
		} else if session.open == 0 && idle < playbackPlayingGrace && !(nearEOF && idle >= 20*time.Second) {
			view.State = "playing"
		}
		if view.State == "playing" {
			view.BitsPerSecond = sessionBitrate(session, now)
		}
		candidates = append(candidates, liveCandidate{PlaybackSession: view, open: session.open > 0})
	}
	live = mergeLiveSessions(candidates)
	sort.Slice(live, func(i, j int) bool {
		if !live[i].StartedAt.Equal(live[j].StartedAt) {
			return live[i].StartedAt.After(live[j].StartedAt)
		}
		return live[i].ID < live[j].ID
	})
	if liveOnly {
		return live, nil
	}
	return live, append([]PlaybackSession(nil), tracker.history...)
}

var (
	resolutionTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(2160p|4k|uhd|1080p|720p|576p|480p)(?:[.\s_-]|$)`)
	rangeStartTag = regexp.MustCompile(`^bytes=(\d+)-`)
)

// qualityLabel turns a release or file name into "4K DV", "1080p HDR", ...
func qualityLabel(name, resolution string) string {
	label := ""
	value := strings.ToLower(resolution)
	// A measured "1920x800" is a wide 1080p film: the width decides, since
	// cinema formats are letterboxed to less height.
	if width, height, ok := strings.Cut(value, "x"); ok {
		w, _ := strconv.Atoi(strings.TrimSpace(width))
		h, _ := strconv.Atoi(strings.TrimSpace(height))
		switch {
		case w >= 3200 || h >= 2000:
			label = "4K"
		case w >= 1800 || h >= 1000:
			label = "1080p"
		case w >= 1200 || h >= 700:
			label = "720p"
		case w > 0:
			label = strconv.Itoa(h) + "p"
		}
	} else {
		switch {
		case strings.Contains(value, "2160") || strings.Contains(value, "4k"):
			label = "4K"
		case strings.Contains(value, "1080"):
			label = "1080p"
		case strings.Contains(value, "720"):
			label = "720p"
		case strings.Contains(value, "576"):
			label = "576p"
		case strings.Contains(value, "480"):
			label = "480p"
		}
	}
	if label == "" {
		if match := resolutionTag.FindStringSubmatch(name); match != nil {
			switch strings.ToLower(match[1]) {
			case "2160p", "4k", "uhd":
				label = "4K"
			default:
				label = strings.ToLower(match[1])
			}
		}
	}
	switch {
	case dolbyVisionTag.MatchString(name):
		label = strings.TrimSpace(label + " DV")
	case hdrTag.MatchString(name):
		label = strings.TrimSpace(label + " HDR")
	}
	return label
}

// rangeStart is the first byte a request asks for; 0 without a Range header.
func rangeStart(r *http.Request) int64 {
	header := r.Header.Get("Range")
	if header == "" {
		return 0
	}
	if match := rangeStartTag.FindStringSubmatch(header); match != nil {
		if value, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			return value
		}
	}
	return -1
}

// deviceName gives a player's user agent a short, readable name.
func deviceName(agent string) string {
	lower := strings.ToLower(agent)
	switch {
	case agent == "":
		return ""
	case strings.Contains(lower, "nuvio"):
		return "Nuvio"
	case strings.Contains(lower, "exoplayer") || strings.Contains(lower, "media3"):
		return "Android-afspiller (Nuvio/Stremio)"
	case strings.Contains(lower, "okhttp"):
		return "Nuvio / Android"
	case strings.Contains(lower, "lavf"):
		return "Nuvio / Afspiller"
	case strings.Contains(lower, "stremio"):
		return "Stremio"
	case strings.Contains(lower, "kodi"):
		return "Kodi"
	case strings.Contains(lower, "infuse"):
		return "Infuse"
	case strings.Contains(lower, "mpv") || strings.Contains(lower, "libmpv"):
		return "mpv"
	case strings.Contains(lower, "vlc"):
		return "VLC"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "appletv") || strings.Contains(lower, "applecoremedia"):
		return "Apple"
	case strings.Contains(lower, "android"):
		return "Android"
	case strings.Contains(lower, "mozilla"):
		return "Browser"
	}
	if name, _, found := strings.Cut(agent, "/"); found && len(name) <= 40 {
		return name
	}
	if len(agent) > 40 {
		return agent[:40]
	}
	return agent
}

// clientAddress is the viewer's address as the reverse proxy saw it.
func clientAddress(r *http.Request) string {
	for _, header := range []string{"X-Forwarded-For", "X-Real-Ip"} {
		if value := strings.TrimSpace(strings.Split(r.Header.Get(header), ",")[0]); value != "" {
			return value
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// parseResponseTotalSize extracts the underlying media file's total byte size
// from Content-Range (206) or Content-Length (200).
func parseResponseTotalSize(code int, header http.Header) int64 {
	switch code {
	case http.StatusPartialContent:
		if _, totalStr, ok := strings.Cut(header.Get("Content-Range"), "/"); ok {
			if total, err := strconv.ParseInt(strings.TrimSpace(totalStr), 10, 64); err == nil && total > 0 {
				return total
			}
		}
	case http.StatusOK:
		if total, err := strconv.ParseInt(strings.TrimSpace(header.Get("Content-Length")), 10, 64); err == nil && total > 0 {
			return total
		}
	}
	return 0
}

// countingWriter reports every byte of a successful video answer to the tracker.
type countingWriter struct {
	http.ResponseWriter
	status  int
	sent    int64
	sized   bool
	onTotal func(total int64)
	report  func(sent int64, done bool)
	last    time.Time
}

func (writer *countingWriter) noteSize() {
	if writer.sized || writer.onTotal == nil {
		return
	}
	writer.sized = true
	if total := parseResponseTotalSize(writer.status, writer.Header()); total > 0 {
		writer.onTotal(total)
	}
}

func (writer *countingWriter) WriteHeader(code int) {
	if writer.status == 0 {
		writer.status = code
		writer.noteSize()
	}
	writer.ResponseWriter.WriteHeader(code)
}

func (writer *countingWriter) Write(data []byte) (int, error) {
	if writer.status == 0 {
		writer.status = http.StatusOK
		writer.noteSize()
	}
	n, err := writer.ResponseWriter.Write(data)
	if writer.status == http.StatusOK || writer.status == http.StatusPartialContent {
		writer.sent += int64(n)
		// Reporting takes the tracker's lock; once a second is enough for a
		// live view and keeps big copies fast.
		if now := time.Now(); now.Sub(writer.last) >= time.Second {
			writer.last = now
			writer.report(writer.sent, false)
		}
	}
	return n, err
}

func (writer *countingWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *countingWriter) Flush() {
	if flusher, ok := writer.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
