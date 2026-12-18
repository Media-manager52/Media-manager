package stremio

import "context"

// MeasurementInsights are the measured upload statistics the addon reads to
// explore smarter. Only the release-group record is needed here; the owner's
// Klargøring page reads the full data from Media Manager's API instead.
type MeasurementInsights struct {
	Groups      []ReleaseGroupInsight
	Reliability []ReleaseGroupReliability
}

// ReleaseGroupReliability is a group's cross-title readability record:
// Rank is +1 (prefer), 0 (neutral) or -1 (demote).
type ReleaseGroupReliability struct {
	Name       string
	Measured   int
	Unreadable int
	Rank       int
}

// ReleaseGroupInsight is one release group's measured record.
type ReleaseGroupInsight struct {
	Name        string
	Measured    int
	DanishAudio int
}

// MeasurementInsightsBackend reads measured upload statistics when wired by
// cmd/media-manager. When nil, exploring keeps today's order (name hints and
// kind only).
type MeasurementInsightsBackend interface {
	MeasurementInsights(ctx context.Context) (MeasurementInsights, error)
}
