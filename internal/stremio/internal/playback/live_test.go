package playback

import (
	"testing"
	"time"
)

func TestState(t *testing.T) {
	now := time.Unix(1000, 0)
	playing := Transfer{BytesSent: MinimumBytes, LastActivity: now}
	for _, tc := range []struct {
		name           string
		change         func(*Transfer)
		active, report string
	}{
		{"probe", func(s *Transfer) { s.BytesSent-- }, "", ""},
		{"zero byte open", func(s *Transfer) { s.Open = true; s.BytesSent = 0 }, "", ""},
		{"first data", func(s *Transfer) { s.Open = true; s.BytesSent = 1 }, "playing", "playing"},
		{"buffer", func(s *Transfer) { s.LastActivity = now.Add(-50*time.Second + 1) }, "playing", "playing"},
		{"idle", func(s *Transfer) { s.Open = true; s.LastActivity = now.Add(-50 * time.Second) }, "paused", "paused"},
		{"seek grace", func(s *Transfer) { s.ClosedAt = now.Add(-3*time.Second + 1) }, "paused", "playing"},
		{"stop", func(s *Transfer) { s.ClosedAt = now.Add(-3 * time.Second) }, "", "playing"},
		{"empty retry", func(s *Transfer) { s.Open = true; s.ClosedAt = now.Add(-4 * time.Second) }, "", "playing"},
		{"near end", func(s *Transfer) {
			s.LastActivity = now.Add(-20 * time.Second)
			s.SizeBytes = 100 << 20
			s.PositionBytes = 96 << 20
		}, "paused", "paused"},
		{"near end open", func(s *Transfer) {
			s.Open = true
			s.LastActivity = now.Add(-20 * time.Second)
			s.SizeBytes = 100 << 20
			s.PositionBytes = 96 << 20
		}, "playing", "playing"},
		{"closed message", func(s *Transfer) { s.Message = true; s.BytesSent = 0 }, "paused", "paused"},
		{"open message", func(s *Transfer) { s.Message = true; s.Open = true; s.BytesSent = 0 }, "playing", "playing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := playing
			tc.change(&s)
			if got := s.State(now, true); got != tc.active {
				t.Errorf("dashboard %q, want %q", got, tc.active)
			}
			if got := s.State(now, false); got != tc.report {
				t.Errorf("report %q, want %q", got, tc.report)
			}
		})
	}
}

func TestBitrate(t *testing.T) {
	now := time.Unix(1000, 0)
	start := Sample{now.Add(-4 * time.Second), 100}
	last := Sample{now.Add(-2 * time.Second), 500}
	for _, tc := range []struct {
		name    string
		samples []Sample
		burst   Sample
		open    bool
		want    int64
	}{
		{"empty", nil, start, true, 0},
		{"wire speed", []Sample{start, last}, start, true, 1600},
		{"buffer drains", []Sample{start, last}, last, false, 800},
		{"first burst", []Sample{last}, start, true, 800},
		{"one second floor", []Sample{{now, 150}}, Sample{now.Add(-time.Millisecond), 100}, true, 400},
		{"counter reset", []Sample{{now, 10}}, start, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Bitrate(tc.samples, tc.burst, tc.open, now); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}
