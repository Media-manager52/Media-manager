package stremio

import (
	"strings"
	"testing"
	"time"
)

func TestSupportCategoriesOfferDanishAudioAndPlainLabels(t *testing.T) {
	if label := supportCategoryLabel("danish_audio"); label != "Mangler dansk tale" {
		t.Fatalf("danish_audio label = %q", label)
	}
	if supportCategoryLabel("unknown") != "" {
		t.Fatal("unknown category got a label")
	}
	seen := map[string]bool{}
	for _, category := range supportCategories {
		if category.Code == "" || category.Label == "" || seen[category.Code] {
			t.Fatalf("bad category %+v", category)
		}
		seen[category.Code] = true
	}
	for _, code := range []string{"danish_audio", "wrong_language"} {
		if !supportLanguageCategory(code) {
			t.Fatalf("%q is not treated as a language report", code)
		}
	}
	for _, code := range []string{"danish_subtitles", "wont_start", "stutters", "wrong_title", "poor_quality", "other", ""} {
		if supportLanguageCategory(code) {
			t.Fatalf("%q is wrongly treated as a language report", code)
		}
	}
}

func TestSessionTelemetryOmitsAddressAndKeepsPlaybackDetails(t *testing.T) {
	at := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	session := PlaybackSession{
		Release: "Frost.2013.ENGLISH.1080p", Source: "Usenet", Indexer: "NZBgeek", Quality: "1080p",
		SizeBytes: 1000, PositionBytes: 400, DurationSeconds: 90, BytesSent: 500, PeakBitsPerSecond: 8000,
		Device: "tv", FailureCode: "none", StartedAt: at, LastActivity: at.Add(time.Minute), Address: "203.0.113.9",
	}
	telemetry := sessionTelemetry(session)
	if _, ok := telemetry["address"]; ok {
		t.Fatal("person's IP address leaked into telemetry")
	}
	if _, ok := telemetry["ttfb_ms"]; ok {
		t.Fatal("ttfb_ms stored when unset")
	}
	for key, want := range map[string]any{
		"release": session.Release, "source": session.Source, "indexer": session.Indexer, "quality": session.Quality,
		"size_bytes": session.SizeBytes, "position_bytes": session.PositionBytes, "duration_seconds": session.DurationSeconds,
		"bytes_sent": session.BytesSent, "peak_bits_per_second": session.PeakBitsPerSecond, "device": session.Device,
		"failure_code": session.FailureCode, "started_at": session.StartedAt, "last_activity": session.LastActivity,
	} {
		if telemetry[key] != want {
			t.Fatalf("telemetry[%q] = %v, want %v", key, telemetry[key], want)
		}
	}
	session.TTFBMs = 250
	if telemetry := sessionTelemetry(session); telemetry["ttfb_ms"] != int64(250) {
		t.Fatalf("ttfb_ms = %v", telemetry["ttfb_ms"])
	}
	for key := range telemetry {
		if strings.Contains(strings.ToLower(key), "ip") || strings.Contains(strings.ToLower(key), "address") {
			t.Fatalf("telemetry exposes address field %q", key)
		}
	}
}
