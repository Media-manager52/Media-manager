package stremio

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
