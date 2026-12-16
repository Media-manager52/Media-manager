package stremio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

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
func (s PlaybackSession) belongsTo(id, name string) bool {
	if id != "" || s.ViewerID != "" {
		return id == s.ViewerID
	}
	return strings.EqualFold(s.Viewer, name)
}

type playbackGroupKey struct {
	viewerID string
	stream   string
	viewer   string
	profile  string
	address  string
	kind     string
	imdb     string
	title    string
	season   int
	episode  int
}

func playbackWatchKey(session PlaybackSession) playbackGroupKey {
	key := playbackGroupKey{
		viewerID: session.ViewerID, viewer: session.Viewer,
		profile: session.Profile,
		address: session.Address,
		kind:    session.Kind,
		season:  session.Season,
		episode: session.Episode,
	}
	if session.ViewerID != "" {
		key.viewer = ""
	}
	if session.IMDb != "" {
		key.imdb = session.IMDb
	} else {
		key.title = session.Title
		if key.title == "" {
			key.stream = session.ID
		}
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
	if existing.RecordID != "" {
		merged.RecordID = existing.RecordID
	} else if incoming.RecordID != "" {
		merged.RecordID = incoming.RecordID
	}
	if earlier.PeakBitsPerSecond > merged.PeakBitsPerSecond {
		merged.PeakBitsPerSecond = earlier.PeakBitsPerSecond
	}
	if merged.TTFBMs == 0 {
		merged.TTFBMs = earlier.TTFBMs
	}
	if merged.Indexer == "" {
		merged.Indexer = earlier.Indexer
	}
	if merged.FailureCode == "" {
		merged.FailureCode = earlier.FailureCode
	}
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
		merged := mergeHistorySessions(tracker.history[bestIdx], finished)
		if merged.RecordID == "" && tracker.backend != nil {
			merged.RecordID = newRecordID()
		}
		tracker.history[bestIdx] = merged
		if tracker.backend != nil {
			copySession := merged
			tracker.writer.enqueue(playbackPersistOp{upsert: &copySession})
		}
		return
	}
	if finished.RecordID == "" && tracker.backend != nil {
		finished.RecordID = newRecordID()
	}
	tracker.history = append([]PlaybackSession{finished}, tracker.history...)
	if tracker.backend != nil {
		copySession := finished
		tracker.writer.enqueue(playbackPersistOp{upsert: &copySession})
	}
}

// ErrPlaybackHistoryWriteUnconfirmed reports that a snapshot write failed or
// committed without a confirmed directory sync, while an asynchronous retry
// can still make the deletion durable later.
var ErrPlaybackHistoryWriteUnconfirmed = errors.New("playback history deletion is pending")

// historyWrite is a finished-history snapshot captured under tracker.mu. The
// caller writes it after unlocking so JSON encoding and disk I/O never run
// while the playback lock is held.
type historyWrite struct {
	version uint64
	history []PlaybackSession
	loadErr error
}

// queueHistoryLocked prunes finished history and returns a snapshot for the
// caller to write after unlocking. With a backend the prune is queued as usual
// and no file snapshot is returned.
func (tracker *playbackTracker) queueHistoryLocked(now time.Time) historyWrite {
	if !tracker.dirty {
		return historyWrite{}
	}
	pruned := false
	keep := tracker.history[:0]
	for _, session := range tracker.history {
		if now.Sub(session.StartedAt) <= playbackHistoryKeep && len(keep) < playbackHistoryMax {
			keep = append(keep, session)
		} else {
			pruned = true
		}
	}
	tracker.history = keep
	if tracker.loadErr != nil {
		// Keep the tracker dirty so recovered history is merged and persisted
		// later, while still bounding the retained in-memory sessions.
		return historyWrite{loadErr: tracker.loadErr}
	}
	if tracker.backend != nil {
		tracker.dirty = false
		if pruned {
			keepAfter := now.Add(-playbackHistoryKeep)
			tracker.writer.enqueue(playbackPersistOp{pruneAt: &keepAfter})
		}
		return historyWrite{}
	}
	tracker.dirty = false
	if tracker.path == "" {
		return historyWrite{}
	}
	tracker.historyVersion++
	return historyWrite{version: tracker.historyVersion, history: append([]PlaybackSession(nil), tracker.history...)}
}

// writeHistory saves a snapshot outside tracker.mu. Ordered versions make
// sure an older snapshot can never overwrite a newer one. A failed snapshot is
// scheduled for retry and its error is returned to callers that confirm a
// destructive operation.
func (tracker *playbackTracker) writeHistory(write historyWrite) error {
	return tracker.writeHistoryWith(write, tracker.historyWriter.write)
}

func (tracker *playbackTracker) writeHistoryConfirmed(write historyWrite) error {
	return tracker.writeHistoryWith(write, tracker.historyWriter.writeConfirmed)
}

// startHistoryWriteLocked launches the single in-flight snapshot writer and
// promotes the newest pending snapshot once it finishes. Caller must hold
// historyWriteMu.
func (tracker *playbackTracker) startHistoryWriteLocked(write historyWrite) {
	tracker.historyWriteActive = true
	tracker.historyWriteActiveVersion = write.version
	go func() {
		err := tracker.writeHistoryConfirmed(write)
		tracker.historyWriteMu.Lock()
		tracker.historyWriteActive = false
		tracker.historyWriteActiveVersion = 0
		tracker.historyWriteResultVersion = write.version
		tracker.historyWriteResultErr = err
		var next *historyWrite
		if pending := tracker.historyWritePending; pending != nil && pending.version > write.version {
			copy := *pending
			next = &copy
		}
		tracker.historyWritePending = nil
		if next != nil {
			tracker.startHistoryWriteLocked(*next)
		}
		if tracker.historyWriteChange != nil {
			close(tracker.historyWriteChange)
			tracker.historyWriteChange = make(chan struct{})
		}
		tracker.historyWriteMu.Unlock()
	}()
}

func (tracker *playbackTracker) writeHistoryConfirmedContext(ctx context.Context, write historyWrite) error {
	if write.version == 0 {
		return tracker.writeHistoryConfirmed(write)
	}
	// The snapshot belongs to a mutation already accepted in memory. Register
	// it before looking at ctx so a canceled confirmation wait can never lose
	// the write; cancellation only bounds how long the caller waits for it.
	tracker.historyWriteMu.Lock()
	if tracker.historyWriteResultVersion >= write.version {
		err := tracker.historyWriteResultErr
		tracker.historyWriteMu.Unlock()
		return err
	}
	if !tracker.historyWriteActive {
		tracker.startHistoryWriteLocked(write)
	} else if write.version > tracker.historyWriteActiveVersion &&
		(tracker.historyWritePending == nil || write.version > tracker.historyWritePending.version) {
		copy := write
		tracker.historyWritePending = &copy
	}
	if tracker.historyWriteChange == nil {
		tracker.historyWriteChange = make(chan struct{})
	}
	change := tracker.historyWriteChange
	tracker.historyWriteMu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-change:
			tracker.historyWriteMu.Lock()
			if tracker.historyWriteResultVersion >= write.version {
				err := tracker.historyWriteResultErr
				tracker.historyWriteMu.Unlock()
				return err
			}
			if tracker.historyWriteChange == nil {
				tracker.historyWriteChange = make(chan struct{})
			}
			change = tracker.historyWriteChange
			tracker.historyWriteMu.Unlock()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (tracker *playbackTracker) writeHistoryWith(write historyWrite, writeFn func(uint64, func() error) error) error {
	if write.version == 0 || write.loadErr != nil {
		return write.loadErr
	}
	save := func() error {
		if err := os.MkdirAll(filepath.Dir(tracker.path), 0o755); err != nil {
			return err
		}
		return writeJSONState(tracker.path, struct {
			Sessions []PlaybackSession `json:"sessions"`
		}{write.history}, 0o600)
	}
	err := writeFn(write.version, save)
	if err != nil {
		logf("playback-history snapshot failed: %v", err)
		tracker.historyRetrier.schedule(write.version, func() error { return tracker.historyWriter.write(write.version, save) })
		return errors.Join(err, ErrPlaybackHistoryWriteUnconfirmed)
	}
	return nil
}

// expireLocked moves sessions nobody read for playbackEndAfter (or
// playbackEOFEndAfter once end credits are reached) to the history; short
// looks at a file are dropped.
func (tracker *playbackTracker) expireLocked(now time.Time) historyWrite {
	for k, until := range tracker.terminatedUntil {
		if !now.Before(until) {
			delete(tracker.terminatedUntil, k)
			delete(tracker.terminatedOwners, k)
		}
	}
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
		if session.isMessage() || session.BytesSent < playbackMinimumBytes {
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
	tracker.notifyIdleLocked(now)
	return tracker.queueHistoryLocked(now)
}

// renameViewer moves a person's live and finished playback to their new
// name, so a renamed person keeps one history. It returns how many history
// rows changed.
func (tracker *playbackTracker) renameViewer(viewerID, oldName, newName string) int {
	oldName = strings.TrimSpace(oldName)
	if tracker == nil || oldName == "" || newName == "" {
		return 0
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	changed := 0
	var write historyWrite
	for i := range tracker.history {
		if tracker.history[i].belongsTo(viewerID, oldName) && tracker.history[i].Viewer != newName {
			tracker.history[i].Viewer = newName
			changed++
		}
	}
	for _, session := range tracker.sessions {
		if session.belongsTo(viewerID, oldName) {
			session.Viewer = newName
		}
	}
	tracker.renameSharingLocked(viewerID, oldName, newName)
	if changed > 0 {
		if tracker.backend != nil {
			tracker.writer.enqueue(playbackPersistOp{viewerID: viewerID, renameOld: oldName, renameNew: newName})
		} else {
			tracker.dirty = true
		}
	}
	if tracker.backend == nil {
		write = tracker.queueHistoryLocked(now)
	}
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	return changed
}

// clearSharedHistory deletes finished history entries recorded on a shared
// profile link (Viewer == "") and reports whether the durable deletion also
// succeeded. The backend clear is always queued, even when no row remains in
// memory, so a retry after a failed database delete cannot become a false
// success.
func (tracker *playbackTracker) clearSharedHistory(ctx context.Context) (int, error) {
	if tracker == nil {
		return 0, nil
	}
	gate, ok := tracker.lockClearGate(ctx)
	if !ok {
		return 0, ctx.Err()
	}
	handedOff := false
	defer func() {
		if !handedOff {
			<-gate
		}
	}()
	if err := tracker.loadHistoryForClear(ctx); err != nil {
		return 0, err
	}
	now := tracker.now()
	if !tracker.lockContext(ctx) {
		return 0, ctx.Err()
	}
	kept := make([]PlaybackSession, 0, len(tracker.history))
	cleared := make([]PlaybackSession, 0, 1)
	removed := 0
	var write historyWrite
	for _, session := range tracker.history {
		if session.Viewer == "" {
			removed++
			cleared = append(cleared, session)
			continue
		}
		kept = append(kept, session)
	}
	backend := tracker.backend
	var clearDone <-chan error
	var clearErr error
	var clearResult chan error
	durableRemoved := 0
	if backend == nil {
		if removed > 0 {
			tracker.history = kept
		}
		// Always snapshot after a clear, even when no row remains in memory:
		// this lets a retry persist the cleared state after an earlier failed
		// snapshot without requiring yet another row to be removed.
		tracker.dirty = true
		write = tracker.queueHistoryLocked(now)
	} else {
		// Queue the deletion while holding the tracker lock so a session that
		// finishes afterwards can only queue its upsert behind this wipe. Only
		// hide the in-memory rows once the durable operation is accepted.
		clearDone, clearErr = tracker.writer.enqueueResult(playbackPersistOp{clearShr: true, clearRemoved: &durableRemoved})
		if clearErr == nil && removed > 0 {
			tracker.history = kept
		}
	}
	tracker.mu.Unlock()
	if backend == nil {
		return removed, tracker.writeHistoryConfirmedContext(ctx, write)
	}
	if clearErr != nil {
		return 0, clearErr
	}
	clearResult = make(chan error, 1)
	handedOff = true
	go func() {
		err := <-clearDone
		if err != nil {
			tracker.restoreSharedHistory(cleared)
		}
		clearResult <- err
		<-gate
	}()
	select {
	case err := <-clearResult:
		if err != nil {
			return removed, err
		}
		return durableRemoved, nil
	case <-ctx.Done():
		return removed, ctx.Err()
	}
}

// restoreSharedHistory puts rows back after a backend clear failed without
// overwriting sessions that finished while the clear was being attempted.
func (tracker *playbackTracker) restoreSharedHistory(cleared []PlaybackSession) {
	if len(cleared) == 0 {
		return
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	for _, session := range cleared {
		exists := false
		for _, existing := range tracker.history {
			if session.RecordID != "" && existing.RecordID == session.RecordID ||
				session.RecordID == "" && existing.RecordID == "" && existing.ID == session.ID && existing.StartedAt.Equal(session.StartedAt) {
				exists = true
				break
			}
		}
		if !exists {
			tracker.history = append(tracker.history, session)
		}
	}
	sort.SliceStable(tracker.history, func(i, j int) bool {
		return sessionEnd(tracker.history[i]).After(sessionEnd(tracker.history[j]))
	})
	tracker.dirty = true
	tracker.queueHistoryLocked(tracker.now())
}

// Flush writes any active or recently finished sessions meeting the minimum
// threshold to durable storage so a graceful restart does not lose them.
func (tracker *playbackTracker) flush() {
	if tracker == nil {
		return
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	var finishedList []PlaybackSession
	for key, session := range tracker.sessions {
		delete(tracker.sessions, key)
		if session.isMessage() || session.BytesSent < playbackMinimumBytes {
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
	write := tracker.queueHistoryLocked(now)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	if tracker.writer != nil {
		tracker.writer.close()
	}
	if tracker.sharing.writer != nil {
		tracker.sharing.writer.close()
	}
}
