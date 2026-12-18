package stremio

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	portalHistoryShown = 5
	portalHistoryMax   = 10
)

// portalHistoryView builds the person's most recent plays, split into the
// first five rows and the rest behind "Vis flere".
func portalHistoryView(tracker *playbackTracker, viewer Viewer, now time.Time) *portalHistory {
	items := portalHistoryItems(tracker, viewer, now)
	history := &portalHistory{Items: items}
	if len(items) > portalHistoryShown {
		history.Items = items[:portalHistoryShown]
		history.More = items[portalHistoryShown:]
	}
	return history
}

// portalHistoryItems lists the person's latest plays, newest first, up to
// ten, with how far they got and the date in plain Danish.
func portalHistoryItems(tracker *playbackTracker, viewer Viewer, now time.Time) []portalHistoryItem {
	if tracker == nil {
		return nil
	}
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	items := make([]portalHistoryItem, 0, portalHistoryMax)
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		poster := s.Poster
		if poster == "" && s.IMDb != "" {
			poster = "https://images.metahub.space/poster/medium/" + s.IMDb + "/img"
		}
		progress := playbackProgressText(s)
		if progress == "" {
			progress = "0 % set"
		}
		items = append(items, portalHistoryItem{
			ID: portalSessionID(s), Title: s.Title, Detail: playbackDetail(s),
			Poster: poster, Progress: progress, When: danishDay(s.LastActivity, now),
		})
		if len(items) == portalHistoryMax {
			break
		}
	}
	return items
}

// portalStreams lists the person's own active streams with a title fallback,
// a device hint and how long each has been playing.
func portalStreams(tracker *playbackTracker, viewer Viewer, now time.Time) []portalStream {
	if tracker == nil {
		return nil
	}
	live, _ := tracker.snapshotFor(true)
	var streams []portalStream
	for _, s := range live {
		if s.Kind == playbackKindMessage || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		title := strings.TrimSpace(s.Title)
		if title == "" {
			title = "Ukendt titel"
		}
		device := s.Device
		if device == "" {
			device = "Ukendt enhed"
		}
		started := s.StartedAt
		if started.IsZero() {
			started = s.LastActivity
		}
		elapsed := max(now.Sub(started), time.Duration(0))
		streams = append(streams, portalStream{
			ID: s.ID, Title: title, Device: device,
			Playing: "I gang i " + danishDuration(int64(elapsed.Seconds())),
		})
	}
	return streams
}

// portalWatches lists the person's own playback of the last days, newest
// first, one line per title or episode.
func portalWatches(tracker *playbackTracker, viewer Viewer, now time.Time) []portalWatch {
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	seen := map[string]bool{}
	var watches []portalWatch
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%d", s.IMDb, s.Title, s.Season, s.Episode)
		if seen[key] {
			continue
		}
		seen[key] = true
		watch := portalWatch{ID: portalSessionID(s), Title: s.Title, When: danishDay(s.LastActivity, now)}
		watch.Detail = playbackDetail(s)
		watch.Done = playbackFinished(s)
		watches = append(watches, watch)
		if len(watches) == 40 {
			break
		}
	}
	return watches
}
