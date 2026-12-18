package stremio

import (
	"net/http"
	"time"
)

// allowsLocked reports whether viewer is allowed to start or continue
// streaming key under their MaxConcurrentStreams limit (0 = unlimited).
// Range requests on an already active stream and switching to another episode
// of the same show from the same address are never blocked.
func (tracker *playbackTracker) allowsLocked(now time.Time, viewer requestViewer, key string, info playbackInfo, r *http.Request) bool {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return true
	}
	if existing := tracker.sessions[key]; existing != nil && !existing.isMessage() {
		info = fillPlaybackInfoFromSession(info, existing.PlaybackSession)
	}
	incoming := PlaybackSession{
		ID:       key,
		ViewerID: viewer.ID, Viewer: viewer.Name,
		Profile: viewer.Profile,
		Kind:    info.Kind,
		Title:   info.Title,
		IMDb:    info.IMDb,
		Season:  info.Season,
		Episode: info.Episode,
		Address: clientAddress(r),
	}
	_, blocked := tracker.incomingBlockedLocked(now, viewer, incoming)
	return !blocked
}

// incomingBlockedLocked returns the number of distinct active watches the
// viewer has for other screens and whether incoming exceeds the limit.
func (tracker *playbackTracker) incomingBlockedLocked(now time.Time, viewer requestViewer, incoming PlaybackSession) (int, bool) {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return 0, false
	}
	incomingWatch := playbackWatchKey(incoming)
	activeWatches := map[playbackGroupKey]struct{}{}
	for _, s := range tracker.sessions {
		if s.isMessage() || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		if s.open == 0 {
			if s.BytesSent < playbackMinimumBytes {
				continue
			}
			idle := now.Sub(s.LastActivity)
			nearEOF := s.SizeBytes >= 16<<20 && s.PositionBytes >= s.SizeBytes*96/100
			if idle >= playbackPlayingGrace || (nearEOF && idle >= 20*time.Second) {
				continue
			}
			// Switching to the next episode of the same show on the same device
			// immediately supersedes the previous closed episode.
			if s.Address == incoming.Address && sameShow(s.PlaybackSession, incoming) {
				continue
			}
		}
		watchKey := playbackWatchKey(s.PlaybackSession)
		if watchKey == incomingWatch {
			return 0, false
		}
		activeWatches[watchKey] = struct{}{}
	}
	count := len(activeWatches)
	return count, count >= viewer.MaxConcurrentStreams
}

func (tracker *playbackTracker) activeWatchCountLocked(now time.Time, viewer requestViewer, incoming *PlaybackSession) int {
	if tracker == nil || viewer.Name == "" {
		return 0
	}
	activeWatches := map[playbackGroupKey]struct{}{}
	for _, s := range tracker.sessions {
		if s.isMessage() || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		if s.open == 0 {
			if s.BytesSent < playbackMinimumBytes {
				continue
			}
			idle := now.Sub(s.LastActivity)
			nearEOF := s.SizeBytes >= 16<<20 && s.PositionBytes >= s.SizeBytes*96/100
			if idle >= playbackPlayingGrace || (nearEOF && idle >= 20*time.Second) {
				continue
			}
			if incoming != nil && s.Address == incoming.Address && sameShow(s.PlaybackSession, *incoming) {
				continue
			}
		}
		activeWatches[playbackWatchKey(s.PlaybackSession)] = struct{}{}
	}
	return len(activeWatches)
}
