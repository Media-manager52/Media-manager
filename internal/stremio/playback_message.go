package stremio

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// streamLimitMessage is the short Danish notice shown instead of the film.
func streamLimitMessage(active int) string {
	if active <= 1 {
		return "Der ses allerede på 1 skærm"
	}
	return fmt.Sprintf("Der ses allerede på %d skærme", active)
}

// limitMessageFor reports whether viewer is over their concurrent stream
// limit for incoming, with the Danish message naming how many screens are
// already watching. It uses the same active-watch rules as admission.
func (tracker *playbackTracker) limitMessageFor(viewer requestViewer, info playbackInfo, address string) (string, bool) {
	if tracker == nil || viewer.Name == "" || viewer.MaxConcurrentStreams <= 0 {
		return "", false
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	incoming := PlaybackSession{
		ViewerID: viewer.ID, Viewer: viewer.Name, Profile: viewer.Profile,
		Kind: info.Kind, Title: info.Title, IMDb: info.IMDb,
		Season: info.Season, Episode: info.Episode, Address: address,
	}
	count, blocked := tracker.incomingBlockedLocked(now, viewer, incoming)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	if !blocked {
		return "", false
	}
	return streamLimitMessage(count), true
}

// recordLimitRefusal notes one refused viewer request for the owner notice.
// Errors never change the player's response.
func (tracker *playbackTracker) recordLimitRefusal(viewer requestViewer) {
	if tracker == nil || tracker.refusals == nil || viewer.Name == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := tracker.refusals.RecordStreamLimitRefusal(ctx, viewer.Name, tracker.now()); err != nil {
		logf("stream limit refusal: %v", err)
	}
}

// viewerLimitMessage names the active screens for the message endpoint;
// it is called after the viewer has already been stopped by the limit.
func (tracker *playbackTracker) viewerLimitMessage(viewer requestViewer) string {
	if tracker == nil {
		return streamLimitMessage(1)
	}
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	count := tracker.activeWatchCountLocked(now, viewer, nil)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	return streamLimitMessage(max(count, 1))
}

// admitMessage tracks the short message video as a live playback entry. It
// never counts as an active watch for the stream limit.
func (tracker *playbackTracker) admitMessage(key string, viewer requestViewer, message string, r *http.Request, size int64, stop context.CancelFunc) func(int64, bool) {
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	if now.Before(tracker.terminatedUntil[key]) {
		tracker.mu.Unlock()
		tracker.writeHistory(write)
		return nil
	}
	for otherKey, other := range tracker.sessions {
		if otherKey != key && other.Kind == playbackKindMessage && other.belongsTo(viewer.ID, viewer.Name) {
			delete(tracker.sessions, otherKey)
		}
	}
	session := tracker.sessions[key]
	if session == nil {
		session = &liveSession{PlaybackSession: PlaybackSession{
			ID: key, ViewerID: viewer.ID, Viewer: viewer.Name, Profile: viewer.Profile,
			Kind: playbackKindMessage, Title: message, Source: "Media Manager",
			FailureCode: concurrentLimitFailure, SizeBytes: size,
			DurationSeconds: playbackMessageSeconds, StartedAt: now,
		}, burstStartAt: now}
		tracker.sessions[key] = session
	} else {
		session.Title = message
		session.SizeBytes = size
		session.FailureCode = concurrentLimitFailure
		if len(session.samples) == 0 || now.Sub(session.samples[len(session.samples)-1].At) > playbackRateWindow {
			session.burstStartAt = now
			session.burstStartSent = session.BytesSent
		}
	}
	unregister := tracker.registerCancelLocked(key, stop)
	session.open++
	session.LastActivity = now
	session.Device, session.Address = deviceName(r.UserAgent()), clientAddress(r)
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	var reported int64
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
		if delta > 0 {
			session.BytesSent += delta
			session.LastActivity = tracker.now()
		}
		if done {
			session.open--
			tracker.notifyIdleLocked(tracker.now())
		}
		tracker.mu.Unlock()
	}
}
