package stremio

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
