package stremio

import (
	"sort"
	"time"
)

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
	return tracker.snapshotMode(false, false)
}

func (tracker *playbackTracker) snapshotFor(liveOnly bool) (live, history []PlaybackSession) {
	return tracker.snapshotMode(liveOnly, false)
}

// liveView is the owner-facing live list. Unlike the internal snapshot used by
// history and reporting, a canceled HTTP transfer leaves this view quickly
// instead of lingering as a paused card for minutes.
func (tracker *playbackTracker) liveView(liveOnly bool) (live, history []PlaybackSession) {
	return tracker.snapshotMode(liveOnly, true)
}

func (tracker *playbackTracker) snapshotMode(liveOnly, activeOnly bool) (live, history []PlaybackSession) {
	now := tracker.now()
	tracker.mu.Lock()
	tracker.loadLocked()
	write := tracker.expireLocked(now)
	tracker.observeSharingLocked(now)
	var candidates []liveCandidate
	for _, session := range tracker.sessions {
		message := session.isMessage()
		if !message && (session.BytesSent == 0 || (session.BytesSent < playbackMinimumBytes && session.open == 0)) {
			continue
		}
		if activeOnly && !session.clientClosedAt.IsZero() && now.Sub(session.clientClosedAt) >= playbackDisconnectedGrace {
			continue
		}
		view := session.PlaybackSession
		idle := now.Sub(session.LastActivity)
		nearEOF := session.SizeBytes >= 16<<20 && session.PositionBytes >= session.SizeBytes*96/100
		view.State = "paused"
		if activeOnly && !session.clientClosedAt.IsZero() {
			// A canceled connection stays inactive until fresh media bytes
			// arrive, even if a zero-byte retry briefly opens a request.
		} else if message {
			if session.open > 0 && idle < playbackPlayingGrace {
				view.State = "playing"
			}
		} else {
			if session.open > 0 && idle < playbackPlayingGrace {
				view.State = "playing"
			} else if session.open == 0 && idle < playbackPlayingGrace && !(nearEOF && idle >= 20*time.Second) {
				view.State = "playing"
			}
			if view.State == "playing" {
				view.BitsPerSecond = sessionBitrate(session, now)
			}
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
	var histCopy []PlaybackSession
	if !liveOnly {
		histCopy = append([]PlaybackSession(nil), tracker.history...)
	}
	tracker.mu.Unlock()
	tracker.writeHistory(write)
	if liveOnly {
		return live, nil
	}
	return live, histCopy
}
