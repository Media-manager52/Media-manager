package stremio

import (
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
