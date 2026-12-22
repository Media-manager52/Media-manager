package stremio

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	portalHistoryShown = 5
	portalHistoryMax   = 10
)

// portalPlayback is what Min side reads of what was played.
type portalPlayback interface {
	snapshot() (live, history []PlaybackSession)
}

// allowedPlayback leaves out the names of titles that are not for the person
// any more. The time they took still counts in the week, and no list shows a
// session without a name.
type allowedPlayback struct {
	portalPlayback
	allowed func(PlaybackSession) bool
}

func (p allowedPlayback) snapshot() (live, history []PlaybackSession) {
	live, history = p.portalPlayback.snapshot()
	live, history = slices.Clone(live), slices.Clone(history)
	for _, sessions := range [][]PlaybackSession{live, history} {
		for i := range sessions {
			if !p.allowed(sessions[i]) {
				sessions[i].Title = ""
			}
		}
	}
	return live, history
}

// watchedBy is what Min side shows the person of what they watched. Somebody
// moved from Unge to Børn no longer sees the films only teenagers may, nor one
// that has left the catalog, which no longer says whom it was for.
func (a *addon) watchedBy(tracker *playbackTracker, viewer Viewer) portalPlayback {
	if !viewer.noTeen() {
		return tracker
	}
	hidden := a.teenOnlyTitles(viewer)
	return allowedPlayback{tracker, func(session PlaybackSession) bool {
		return !hidden[session.IMDb] && a.kidsAllowed(target{Kind: session.Kind, IMDb: session.IMDb})
	}}
}

// portalHistoryView builds the person's most recent plays, split into the
// first five rows and the rest behind "Vis flere".
func portalHistoryView(tracker portalPlayback, viewer Viewer, now time.Time) *portalHistory {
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
func portalHistoryItems(tracker portalPlayback, viewer Viewer, now time.Time) []portalHistoryItem {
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
func portalWatches(tracker portalPlayback, viewer Viewer, now time.Time) []portalWatch {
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
