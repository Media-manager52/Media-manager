package streamingstore

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// MeasurementInsights is what real upload measurements taught about Danish
// speech and Danish subtitles: per indexer, per release-name hint and per
// release group.
type MeasurementInsights struct {
	Indexers []IndexerInsight      `json:"indexers"`
	Hints    []NameHintInsight     `json:"hints"`
	Groups   []ReleaseGroupInsight `json:"groups"`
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

const (
	noNameHint               = "none"
	insightsGroupMinMeasured = 2
	insightsGroupLimit       = 30
)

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

// nameHints is the order a title is classified in: the first matching pattern
// wins. The patterns follow premeasure's name hints: NORDIC, DANISH and MULTI
// as words, then DK between separators.
var nameHints = []struct {
	label   string
	pattern *regexp.Regexp
}{
	{"NORDiC", regexp.MustCompile(`(?i)\bnordic\b`)},
	{"DANiSH", regexp.MustCompile(`(?i)\bdanish\b`)},
	{"MULTi", regexp.MustCompile(`(?i)\bmulti\b`)},
	{"DK", regexp.MustCompile(`(?i)[.\- ]dk[.\- ]`)},
}

// nameHint classifies one release title into exactly one hint.
func nameHint(title string) string {
	for _, hint := range nameHints {
		if hint.pattern.MatchString(title) {
			return hint.label
		}
	}
	return noNameHint
}

// releaseGroupName is the text after the last "-" of a release title,
// lowercased and alphanumeric only; "" when there is no group.
func releaseGroupName(title string) string {
	index := strings.LastIndex(title, "-")
	if index < 0 {
		return ""
	}
	return normalizeReleaseGroup(title[index+1:])
}

func normalizeReleaseGroup(value string) string {
	var group strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			group.WriteRune(r)
		}
	}
	return group.String()
}

// MeasurementInsights computes the owner-facing statistics over every
// measured upload: Danish audio and Danish subtitles per indexer, per name
// hint and (for uploads without a Danish hint) per release group. Only rows
// with outcome measured count. Reads only.
func (store *Streaming) MeasurementInsights(ctx context.Context) (MeasurementInsights, error) {
	insights := MeasurementInsights{Indexers: []IndexerInsight{}, Hints: []NameHintInsight{}, Groups: []ReleaseGroupInsight{}}
	rows, err := store.Pool.Query(ctx, `
		SELECT indexer.id::text, indexer.name, measurement.title,
			`+danishAudioTrackSQL+`,
			EXISTS (
				SELECT 1 FROM jsonb_array_elements(
					CASE WHEN jsonb_typeof(measurement.media->'subtitles') = 'array' THEN measurement.media->'subtitles' ELSE '[]'::jsonb END
				) AS track
				WHERE lower(CASE WHEN jsonb_typeof(track) = 'object' THEN track->>'language' ELSE '' END) IN ('da','dan','danish')
					AND track->>'external' IS DISTINCT FROM 'true'
					AND track->>'forced' IS DISTINCT FROM 'true'
			)
		FROM stream_media_measurements measurement
		JOIN integration_instances indexer ON indexer.id = measurement.integration_id
		WHERE measurement.outcome = 'measured'`)
	if err != nil {
		return MeasurementInsights{}, err
	}
	defer rows.Close()

	indexers := map[string]*IndexerInsight{}
	hints := map[string]*NameHintInsight{}
	type groupTally struct{ measured, danishAudio int }
	groups := map[string]*groupTally{}
	for rows.Next() {
		var integrationID, indexer, title string
		var danishAudio, danishSubtitles bool
		if err := rows.Scan(&integrationID, &indexer, &title, &danishAudio, &danishSubtitles); err != nil {
			return MeasurementInsights{}, err
		}
		byIndexer := indexers[integrationID]
		if byIndexer == nil {
			byIndexer = &IndexerInsight{IntegrationID: integrationID, Name: indexer}
			indexers[integrationID] = byIndexer
		}
		byIndexer.Measured++
		if danishAudio {
			byIndexer.DanishAudio++
		}
		if danishSubtitles {
			byIndexer.DanishSubtitles++
		}

		hint := nameHint(title)
		byHint := hints[hint]
		if byHint == nil {
			byHint = &NameHintInsight{Hint: hint}
			hints[hint] = byHint
		}
		byHint.Measured++
		if danishAudio {
			byHint.DanishAudio++
		}
		if danishSubtitles {
			byHint.DanishSubtitles++
		}

		if hint != noNameHint {
			continue
		}
		group := releaseGroupName(title)
		if group == "" {
			continue
		}
		tally := groups[group]
		if tally == nil {
			tally = &groupTally{}
			groups[group] = tally
		}
		tally.measured++
		if danishAudio {
			tally.danishAudio++
		}
	}
	if err := rows.Err(); err != nil {
		return MeasurementInsights{}, err
	}

	for _, insight := range indexers {
		insights.Indexers = append(insights.Indexers, *insight)
	}
	sort.Slice(insights.Indexers, func(i, j int) bool {
		if insights.Indexers[i].Measured != insights.Indexers[j].Measured {
			return insights.Indexers[i].Measured > insights.Indexers[j].Measured
		}
		if insights.Indexers[i].Name != insights.Indexers[j].Name {
			return insights.Indexers[i].Name < insights.Indexers[j].Name
		}
		return insights.Indexers[i].IntegrationID < insights.Indexers[j].IntegrationID
	})
	for _, hint := range nameHints {
		byHint := hints[hint.label]
		if byHint == nil {
			byHint = &NameHintInsight{Hint: hint.label}
		}
		insights.Hints = append(insights.Hints, *byHint)
	}
	if byHint := hints[noNameHint]; byHint != nil {
		insights.Hints = append(insights.Hints, *byHint)
	} else {
		insights.Hints = append(insights.Hints, NameHintInsight{Hint: noNameHint})
	}
	for name, tally := range groups {
		if tally.measured < insightsGroupMinMeasured {
			continue
		}
		insights.Groups = append(insights.Groups, ReleaseGroupInsight{Name: name, Measured: tally.measured, DanishAudio: tally.danishAudio})
	}
	sort.Slice(insights.Groups, func(i, j int) bool {
		a, b := insights.Groups[i], insights.Groups[j]
		if left, right := a.DanishAudio*b.Measured, b.DanishAudio*a.Measured; left != right {
			return left > right
		}
		if a.Measured != b.Measured {
			return a.Measured > b.Measured
		}
		return a.Name < b.Name
	})
	if len(insights.Groups) > insightsGroupLimit {
		insights.Groups = insights.Groups[:insightsGroupLimit]
	}
	return insights, nil
}
