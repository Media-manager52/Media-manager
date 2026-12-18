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

// formatSuffixes are trailing release-format words after a "-" that are not
// release groups (for example WEB-DL and Blu-Ray).
var formatSuffixes = map[string]bool{
	"dl": true, "ray": true, "rip": true, "web": true, "webdl": true, "webrip": true,
	"bluray": true, "bdrip": true, "brrip": true, "hdrip": true, "hdtv": true,
	"remux": true, "x264": true, "x265": true, "h264": true, "h265": true,
	"hevc": true, "av1": true, "aac": true, "ac3": true, "dts": true,
	"proper": true, "repack": true, "internal": true,
}

// releaseGroupName is the text after the last "-" of a release title,
// lowercased and alphanumeric only; "" when there is no group or the suffix
// is a release format such as WEB-DL.
func releaseGroupName(title string) string {
	index := strings.LastIndex(title, "-")
	if index < 0 || index < strings.LastIndex(title, ".") {
		return ""
	}
	group := normalizeReleaseGroup(title[index+1:])
	if group == "" || isFormatSuffix(group) {
		return ""
	}
	return group
}

// isFormatSuffix catches both single format words and compound tails such as
// DDP5.1/H264 that survive normalization when a title has no release group.
func isFormatSuffix(group string) bool {
	if formatSuffixes[group] {
		return true
	}
	for _, prefix := range []string{"dl", "ray", "rip", "web", "bluray", "bdrip", "brrip", "hdrip", "hdtv", "remux", "x264", "x265", "h264", "h265", "hevc", "av1", "aac", "ac3", "eac3", "dts", "ddp", "dd", "truehd", "atmos", "flac", "opus", "10bit", "hdr"} {
		if strings.HasPrefix(group, prefix) {
			return true
		}
	}
	return false
}

var reliabilityTitleMetadata = regexp.MustCompile(`^(?:(?:19|20)[0-9]{2}|nordic|danish|multi|dk|dkdub|s[0-9]{1,3}(?:e[0-9]{1,4})?|e[0-9]{1,4}|2160p|1080p|720p|480p|4k|uhd|hdr|hdr10|web|webdl|webrip|web-?dl|bluray|blu-?ray|bdrip|brrip|hdrip|remux|hdtv|dvdrip)$`)

// reliabilityTitleKey groups releases of the same title across resolutions,
// language tags and episode markers, so one film copied many times cannot
// satisfy the cross-title requirement.
func reliabilityTitleKey(title string) string {
	tokens := strings.FieldsFunc(title, func(r rune) bool {
		return r == '.' || r == ' ' || r == '_' || r == '-'
	})
	var key strings.Builder
	for _, token := range tokens {
		lower := strings.ToLower(token)
		if key.Len() > 0 && reliabilityTitleMetadata.MatchString(lower) {
			break
		}
		for _, r := range lower {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				key.WriteRune(r)
			}
		}
	}
	return key.String()
}

type reliabilityTally struct {
	measured, unreadable int
	titles               map[string]struct{}
	uploads              map[string]string
}

func addReliabilityMeasurement(tallies map[string]*reliabilityTally, title, outcome, hash, part string) {
	group := releaseGroupName(title)
	if group == "" {
		return
	}
	tally := tallies[group]
	if tally == nil {
		tally = &reliabilityTally{titles: map[string]struct{}{}, uploads: map[string]string{}}
		tallies[group] = tally
	}
	if key := reliabilityTitleKey(title); key != "" {
		tally.titles[key] = struct{}{}
	}
	key := hash + "|" + part
	if hash == "" {
		key = title + "|" + part
	}
	if previous, duplicate := tally.uploads[key]; duplicate {
		// Same upload seen through two indexers: unreadable wins regardless of
		// scan order, so duplicate rows can never hide a bad copy.
		if previous == "unreadable" || outcome != "unreadable" {
			return
		}
		tally.measured--
		tally.unreadable++
		tally.uploads[key] = "unreadable"
		return
	}
	tally.uploads[key] = outcome
	if outcome == "unreadable" {
		tally.unreadable++
	} else {
		tally.measured++
	}
}

func finalizeReliabilityGroups(tallies map[string]*reliabilityTally) []ReleaseGroupReliability {
	all := make([]ReleaseGroupReliability, 0, len(tallies))
	for name, tally := range tallies {
		if tally.measured+tally.unreadable < reliabilityGroupMinAttempts {
			continue
		}
		all = append(all, ReleaseGroupReliability{
			Name: name, Measured: tally.measured, Unreadable: tally.unreadable,
			Rank: reliabilityRank(tally.measured, tally.unreadable, len(tally.titles)),
		})
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Rank != b.Rank {
			return a.Rank > b.Rank
		}
		if a.Measured != b.Measured {
			return a.Measured > b.Measured
		}
		return a.Name < b.Name
	})
	// Keep every preferred and demoted group; only trim neutral filler on the
	// owner-facing list so a demotion can never be pushed out by neutral data.
	ranked := 0
	for _, group := range all {
		if group.Rank != 0 {
			ranked++
		}
	}
	keepNeutral := reliabilityGroupLimit - ranked
	if keepNeutral < 0 {
		keepNeutral = 0
	}
	out := make([]ReleaseGroupReliability, 0, min(reliabilityGroupLimit, len(all)))
	for _, group := range all {
		if group.Rank != 0 {
			out = append(out, group)
			continue
		}
		if keepNeutral > 0 {
			out = append(out, group)
			keepNeutral--
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Rank != b.Rank {
			return a.Rank > b.Rank
		}
		if a.Measured != b.Measured {
			return a.Measured > b.Measured
		}
		return a.Name < b.Name
	})
	return out
}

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
