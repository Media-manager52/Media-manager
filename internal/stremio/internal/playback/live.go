// Package playback decides which transfers belong on the live dashboard.
// It consumes measurements only. The addon owns the clock, locks, storage,
// stream admission, history and network connections.
package playback

import "time"

const (
	PlayingGrace = 50 * time.Second
	// Hide a canceled connection after a short grace period for seeking.
	DisconnectedGrace = 3 * time.Second
	MinimumBytes      = 1 << 20
)

// Transfer is a point-in-time snapshot. It carries no viewer credentials.
type Transfer struct {
	Open, Message                       bool
	LastActivity, ClosedAt              time.Time
	BytesSent, SizeBytes, PositionBytes int64
}

// State returns an empty string for a hidden transfer. The reporting snapshot
// keeps disconnected sessions until the tracker retires them.
func (s Transfer) State(now time.Time, activeOnly bool) string {
	if !s.Message && (s.BytesSent == 0 || (!s.Open && s.BytesSent < MinimumBytes)) {
		return ""
	}
	if activeOnly && !s.ClosedAt.IsZero() {
		if now.Sub(s.ClosedAt) >= DisconnectedGrace {
			return ""
		}
		// Reopening without sending data is not evidence of playback.
		return "paused"
	}
	idle := now.Sub(s.LastActivity)
	if idle >= PlayingGrace {
		return "paused"
	}
	if !s.Open {
		nearEnd := s.SizeBytes >= 16<<20 && s.PositionBytes >= s.SizeBytes*96/100
		if s.Message || (nearEnd && idle >= 20*time.Second) {
			return "paused"
		}
	}
	return "playing"
}

// Sample records cumulative bytes at a point in the transfer.
type Sample struct {
	At    time.Time
	Bytes int64
}

// Bitrate estimates bits per second from an open transfer or a buffered burst.
// Samples are oldest first. No samples or a counter reset may yield zero.
func Bitrate(samples []Sample, burst Sample, open bool, now time.Time) int64 {
	if len(samples) == 0 {
		return 0
	}
	last := samples[len(samples)-1]
	if open {
		if len(samples) > 1 {
			first := samples[0]
			if seconds := last.At.Sub(first.At).Seconds(); seconds > 0 && last.Bytes > first.Bytes {
				return int64(float64(last.Bytes-first.Bytes) * 8 / seconds)
			}
		}
		delta := last.Bytes - burst.Bytes
		seconds := max(last.At.Sub(burst.At).Seconds(), now.Sub(burst.At).Seconds())
		if delta > 0 && seconds > 0 {
			return int64(float64(delta) * 8 / max(seconds, 1))
		}
		return 0
	}
	startAt, startBytes := burst.At, burst.Bytes
	if len(samples) > 1 && samples[0].Bytes < last.Bytes && (startAt.IsZero() || samples[0].At.Before(startAt)) {
		startAt, startBytes = samples[0].At, samples[0].Bytes
	}
	delta := last.Bytes - startBytes
	if delta <= 0 || startAt.IsZero() {
		return 0
	}
	seconds := max(now.Sub(startAt).Seconds(), 1)
	return int64(float64(delta) * 8 / seconds)
}
