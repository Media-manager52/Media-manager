package stremio

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// portalWeekSummary is the person's own watch time and three most watched
// titles in the current week, which starts Monday morning Danish time.
func portalWeekSummary(tracker *playbackTracker, viewer Viewer, now time.Time) *portalWeek {
	start := weekStart(now)
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	var watched float64
	type titleCount struct {
		Title string
		Plays int
	}
	counts := map[string]*titleCount{}
	for _, s := range sessions {
		at := s.StartedAt
		if at.IsZero() {
			at = s.LastActivity
		}
		if at.Before(start) || at.After(now) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		if s.State == "failed" || s.FailureCode != "" {
			continue
		}
		watched += playbackWatchedSeconds(s.DurationSeconds, s.PositionBytes, s.SizeBytes)
		title := strings.TrimSpace(s.Title)
		if title == "" {
			continue
		}
		key := strings.ToLower(title) + "\x00" + s.Kind
		entry, ok := counts[key]
		if !ok {
			entry = &titleCount{Title: title}
			counts[key] = entry
		}
		entry.Plays++
	}
	titles := make([]*titleCount, 0, len(counts))
	for _, entry := range counts {
		titles = append(titles, entry)
	}
	sort.Slice(titles, func(i, j int) bool {
		if titles[i].Plays != titles[j].Plays {
			return titles[i].Plays > titles[j].Plays
		}
		return strings.ToLower(titles[i].Title) < strings.ToLower(titles[j].Title)
	})
	if len(titles) > 3 {
		titles = titles[:3]
	}
	week := &portalWeek{Watched: danishWeekDuration(watched)}
	for _, entry := range titles {
		count := fmt.Sprintf("%d gange", entry.Plays)
		if entry.Plays == 1 {
			count = "1 gang"
		}
		week.Titles = append(week.Titles, portalWeekTitle{Title: entry.Title, Count: count})
	}
	return week
}

// weekStart is Monday 00:00 in the Danish calendar week that contains now.
func weekStart(now time.Time) time.Time {
	at := now.In(copenhagen)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, copenhagen)
	offset := (int(at.Weekday()) + 6) % 7
	return day.AddDate(0, 0, -offset)
}

// playbackWatchedSeconds estimates watch time from how far through the file
// the player got, the same way the owner overview does.
func playbackWatchedSeconds(durationSeconds float64, positionBytes, sizeBytes int64) float64 {
	if durationSeconds <= 0 || positionBytes <= 0 {
		return 0
	}
	if sizeBytes <= 0 {
		return durationSeconds
	}
	if positionBytes > sizeBytes {
		positionBytes = sizeBytes
	}
	return durationSeconds * float64(positionBytes) / float64(sizeBytes)
}

func danishWeekDuration(seconds float64) string {
	if seconds <= 0 {
		return "0 min"
	}
	return danishDuration(int64(math.Round(seconds)))
}

func playbackFinished(s PlaybackSession) bool {
	return s.SizeBytes > 0 && s.PositionBytes*10 >= s.SizeBytes*9
}

func playbackDetail(s PlaybackSession) string {
	if s.Season > 0 || s.Episode > 0 {
		return fmt.Sprintf("sæson %d, afsnit %d", s.Season, s.Episode)
	}
	if s.Year > 0 {
		return fmt.Sprintf("(%d)", s.Year)
	}
	return ""
}
