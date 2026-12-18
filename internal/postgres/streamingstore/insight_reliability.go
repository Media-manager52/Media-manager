package streamingstore

import (
	"context"
	"sort"
	"strings"
	"unicode"
)

// ReleaseGroupReliability is the lightweight query used by live stream lists:
// it only needs titles, outcomes, upload hashes and parts, not the JSON media
// scans required for owner-facing Danish insights.
func (store *Streaming) ReleaseGroupReliability(ctx context.Context) ([]ReleaseGroupReliability, error) {
	rows, err := store.Pool.Query(ctx, `
		SELECT title, outcome, encode(nzb_sha256, 'hex'), part
		FROM stream_media_measurements`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tallies := map[string]*reliabilityTally{}
	for rows.Next() {
		var title, outcome, hash, part string
		if err := rows.Scan(&title, &outcome, &hash, &part); err != nil {
			return nil, err
		}
		addReliabilityMeasurement(tallies, title, outcome, hash, part)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return finalizeReliabilityGroups(tallies), nil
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
	insights := MeasurementInsights{Indexers: []IndexerInsight{}, Hints: []NameHintInsight{}, Groups: []ReleaseGroupInsight{}, ReliabilityGroups: []ReleaseGroupReliability{}}
	rows, err := store.Pool.Query(ctx, `
		SELECT indexer.id::text, indexer.name, measurement.title, measurement.outcome,
			encode(measurement.nzb_sha256, 'hex'), measurement.part,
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
		JOIN integration_instances indexer ON indexer.id = measurement.integration_id`)
	if err != nil {
		return MeasurementInsights{}, err
	}
	defer rows.Close()

	indexers := map[string]*IndexerInsight{}
	hints := map[string]*NameHintInsight{}
	type groupTally struct{ measured, danishAudio int }
	groups := map[string]*groupTally{}
	reliability := map[string]*reliabilityTally{}
	for rows.Next() {
		var integrationID, indexer, title, outcome, hash, part string
		var danishAudio, danishSubtitles bool
		if err := rows.Scan(&integrationID, &indexer, &title, &outcome, &hash, &part, &danishAudio, &danishSubtitles); err != nil {
			return MeasurementInsights{}, err
		}
		addReliabilityMeasurement(reliability, title, outcome, hash, part)
		if outcome != "measured" {
			continue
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
	insights.ReliabilityGroups = finalizeReliabilityGroups(reliability)
	return insights, nil
}
