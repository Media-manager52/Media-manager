package streamingstore

// MeasurementInsights is what real upload measurements taught about Danish
// speech and Danish subtitles: per indexer, per release-name hint and per
// release group.
type MeasurementInsights struct {
	Indexers          []IndexerInsight          `json:"indexers"`
	Hints             []NameHintInsight         `json:"hints"`
	Groups            []ReleaseGroupInsight     `json:"groups"`
	ReliabilityGroups []ReleaseGroupReliability `json:"reliability_groups"`
}

// IndexerInsight is one indexer's measured uploads.
type IndexerInsight struct {
	// IntegrationID keeps two indexers with the same display name apart.
	IntegrationID   string `json:"integration_id"`
	Name            string `json:"name"`
	Measured        int    `json:"measured"`
	DanishAudio     int    `json:"danish_audio"`
	DanishSubtitles int    `json:"danish_subtitles"`
}

// NameHintInsight is the measured record of uploads whose title carries one
// name hint: NORDiC, DANiSH, MULTi, DK or none (no Danish hint).
type NameHintInsight struct {
	Hint            string `json:"hint"`
	Measured        int    `json:"measured"`
	DanishAudio     int    `json:"danish_audio"`
	DanishSubtitles int    `json:"danish_subtitles"`
}

// ReleaseGroupInsight is the measured Danish-audio record of one release
// group among uploads whose title carries no Danish hint.
type ReleaseGroupInsight struct {
	Name        string `json:"name"`
	Measured    int    `json:"measured"`
	DanishAudio int    `json:"danish_audio"`
}

// ReleaseGroupReliability is how reliably one release group's uploads could
// be read by ffprobe across titles. Rank is +1 (prefer), 0 (neutral) or -1
// (demote).
type ReleaseGroupReliability struct {
	Name       string `json:"name"`
	Measured   int    `json:"measured"`
	Unreadable int    `json:"unreadable"`
	Rank       int    `json:"rank"`
}

const (
	noNameHint                  = "none"
	insightsGroupMinMeasured    = 2
	insightsGroupLimit          = 30
	reliabilityGroupMinAttempts = 2
	reliabilityMinAttempts      = 10
	reliabilityGroupLimit       = 50
)

// reliabilityRank is the conservative learning rule: a group needs at least
// 10 independent attempts across at least two titles; at most 10 %
// unreadable earns a preference, 30 % or more earns a demotion. Everything
// else stays neutral.
func reliabilityRank(measured, unreadable, distinctTitles int) int {
	attempts := measured + unreadable
	if attempts < reliabilityMinAttempts || distinctTitles < 2 {
		return 0
	}
	if unreadable*10 <= attempts {
		return 1
	}
	if unreadable*10 >= attempts*3 {
		return -1
	}
	return 0
}

// danishAudioTrackSQL is true when a measurement has programme audio in
// Danish. Commentary and audio description (extra) are not programme audio.
// The expression expects the measurement table under the alias measurement.
const danishAudioTrackSQL = `EXISTS (
	SELECT 1 FROM jsonb_array_elements(
		CASE WHEN jsonb_typeof(measurement.media->'audio') = 'array' THEN measurement.media->'audio' ELSE '[]'::jsonb END
	) AS track
	WHERE lower(CASE WHEN jsonb_typeof(track) = 'object' THEN track->>'language' ELSE '' END) IN ('da','dan','danish')
		AND track->>'extra' IS DISTINCT FROM 'true'
)`
