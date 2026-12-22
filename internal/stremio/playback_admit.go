package stremio

import (
	"context"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/stremio/internal/playback"
)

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
		if len(session.samples) == 0 || now.Sub(session.samples[len(session.samples)-1].At) > playbackRateWindow {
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
			session.samples = append(session.samples, playback.Sample{At: at, Bytes: session.BytesSent})
			cut := 0
			for cut < len(session.samples)-1 && at.Sub(session.samples[cut].At) > playbackRateWindow {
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
				completed, canceled := false, requestCtx.Err() != nil
				if outcome, ok := requestCtx.Value(playbackTransferOutcomeKey{}).(*playbackTransferOutcome); ok && outcome != nil {
					completed, canceled = outcome.completed, canceled || outcome.disconnected
				}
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
