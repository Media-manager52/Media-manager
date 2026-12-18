package stremio

import (
	"fmt"
	"html/template"
	"sort"
	"strings"
	"time"

	"rsc.io/qr"
)

// portalContinueItems lists titles the person started in the last days but
// did not finish, newest first, with how far they got.
func portalContinueItems(tracker *playbackTracker, viewer Viewer, now time.Time) []portalContinue {
	live, history := tracker.snapshot()
	sessions := append(append([]PlaybackSession(nil), live...), history...)
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].LastActivity.After(sessions[j].LastActivity) })
	since := now.Add(-portalHistoryDays * 24 * time.Hour)
	seen := map[string]bool{}
	var items []portalContinue
	for _, s := range sessions {
		if s.Title == "" || s.LastActivity.Before(since) || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%d", s.IMDb, s.Title, s.Season, s.Episode)
		if seen[key] {
			continue
		}
		seen[key] = true
		if playbackFinished(s) || s.PositionBytes <= 0 {
			continue
		}
		progress := playbackProgressText(s)
		if progress == "" {
			continue
		}
		items = append(items, portalContinue{Title: s.Title, Detail: playbackDetail(s), Progress: progress})
		if len(items) == 10 {
			break
		}
	}
	return items
}

func playbackProgressText(s PlaybackSession) string {
	if s.SizeBytes <= 0 || s.PositionBytes <= 0 {
		return ""
	}
	if s.DurationSeconds > 0 {
		total := int64(s.DurationSeconds)
		if total < 60 {
			return "under 1 min"
		}
		watched := total * s.PositionBytes / s.SizeBytes
		if watched < 60 {
			return "lige startet af " + danishDuration(total)
		}
		return danishDuration(watched) + " af " + danishDuration(total)
	}
	percent := s.PositionBytes * 100 / s.SizeBytes
	if percent > 100 {
		percent = 100
	}
	return fmt.Sprintf("%d %% set", percent)
}

func danishDuration(seconds int64) string {
	if seconds < 60 {
		return "under 1 min"
	}
	minutes := seconds / 60
	hours := minutes / 60
	rem := minutes % 60
	if hours == 0 {
		return fmt.Sprintf("%d min", minutes)
	}
	if rem == 0 {
		return fmt.Sprintf("%d t", hours)
	}
	return fmt.Sprintf("%d t %d min", hours, rem)
}

var danishMonths = []string{"jan.", "feb.", "mar.", "apr.", "maj", "jun.", "jul.", "aug.", "sep.", "okt.", "nov.", "dec."}

func danishDay(at, now time.Time) string {
	at, now = at.In(copenhagen), now.In(copenhagen)
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch day(at) {
	case day(now):
		return "i dag"
	case day(now.AddDate(0, 0, -1)):
		return "i går"
	}
	_, month, date := at.Date()
	return fmt.Sprintf("%d. %s", date, danishMonths[month-1])
}

// qrSVG draws text as a QR code without scripts or images from elsewhere.
func qrSVG(text string) template.HTML {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	var path strings.Builder
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	// Only digits and path letters are written into the markup.
	return template.HTML(fmt.Sprintf(`<svg role="img" aria-label="QR-kode med din adresse" viewBox="-2 -2 %d %d" xmlns="http://www.w3.org/2000/svg" shape-rendering="crispEdges"><path fill="#000" d="%s"/></svg>`, code.Size+4, code.Size+4, path.String()))
}
