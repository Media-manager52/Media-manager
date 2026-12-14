package stremio

import (
	"context"
	"errors"
	"time"
)

// SupportReport is a problem a person reports from Min side about one of
// their own playbacks. Telemetry comes from the server's playback record.
type SupportReport struct {
	ViewerID, Viewer, Profile, SessionID string
	Title, IMDb, Kind                    string
	Season, Episode                      int
	Category, Message                    string
	Telemetry                            map[string]any
}

// SupportStatus is how one of the person's own reports stands.
type SupportStatus struct {
	Title, Category, Status, Reply string
	Season, Episode                int
	CreatedAt                      time.Time
}

// SupportBackend stores reports in PostgreSQL when wired by cmd/media-manager.
// Without it Min side offers no report button.
type SupportBackend interface {
	Report(ctx context.Context, report SupportReport) error
	ForViewer(ctx context.Context, viewerID, viewer, profile string) ([]SupportStatus, error)
}

// ErrSupportLimit is returned when a person reported too much today.
var ErrSupportLimit = errors.New("too many reports today")

// supportCategories are the choices on Min side, in display order.
var supportCategories = []struct{ Code, Label string }{
	{"danish_audio", "Mangler dansk tale"},
	{"danish_subtitles", "Mangler danske undertekster"},
	{"stutters", "Hakker eller stopper"},
	{"wrong_title", "Forkert film eller afsnit"},
	{"poor_quality", "Dårlig billedkvalitet"},
	{"other", "Andet"},
}

func supportCategoryLabel(code string) string {
	for _, category := range supportCategories {
		if category.Code == code {
			return category.Label
		}
	}
	return ""
}

// sessionTelemetry is what the owner needs to act on a report: what played,
// from where and how it went. The person's IP address is left out.
func sessionTelemetry(s PlaybackSession) map[string]any {
	telemetry := map[string]any{
		"release": s.Release, "source": s.Source, "indexer": s.Indexer, "quality": s.Quality,
		"size_bytes": s.SizeBytes, "position_bytes": s.PositionBytes, "duration_seconds": s.DurationSeconds,
		"bytes_sent": s.BytesSent, "peak_bits_per_second": s.PeakBitsPerSecond, "device": s.Device,
		"failure_code": s.FailureCode, "started_at": s.StartedAt, "last_activity": s.LastActivity,
	}
	if s.TTFBMs > 0 {
		telemetry["ttfb_ms"] = s.TTFBMs
	}
	return telemetry
}
