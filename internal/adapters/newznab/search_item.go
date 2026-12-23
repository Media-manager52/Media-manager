package newznab

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/releases"
)

type itemBuilder struct {
	element   string
	title     string
	guid      string
	link      string
	category  []string
	published string
	fields    []releases.RawField
}

func (builder *itemBuilder) text(element, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	switch element {
	case "title":
		builder.title += value
	case "guid":
		builder.guid += value
	case "link":
		builder.link += value
	case "category":
		builder.category = append(builder.category, value)
	case "pubdate":
		builder.published += value
	}
}

func (builder *itemBuilder) finish(indexerID, operation string, observedAt time.Time, bodyHash string) releases.Observation {
	sanitizedFields := SanitizeRawFields(builder.fields)
	nativeGUID, conflictingAttributeGUID := nativeAttributeGUID(sanitizedFields)
	if nativeGUID == "" {
		nativeGUID = SanitizeProviderValue(strings.TrimSpace(builder.guid))
	}
	observation := releases.Observation{ID: uuid.NewV7(), Operation: operation, NativeGUID: nativeGUID, Title: SanitizeProviderValue(strings.TrimSpace(builder.title)), DownloadURL: SanitizeProviderValue(strings.TrimSpace(builder.link)), Fields: sanitizedFields, BodyHash: bodyHash, ObservedAt: observedAt.UTC(), ParseVersion: "newznab-v1"}
	if parsed, err := uuid.Parse(indexerID); err == nil {
		observation.IndexerID = parsed
	}
	if conflictingAttributeGUID {
		observation.Problems = append(observation.Problems, "conflicting Newznab guid attributes; RSS guid retained")
	}
	for _, category := range builder.category {
		observation.Fields = append(observation.Fields, releases.RawField{Name: "category", Value: category, Ordinal: len(observation.Fields)})
	}
	if observation.NativeGUID == "" {
		weak := sha256.Sum256([]byte(observation.Title + "\x00" + observation.DownloadURL + "\x00" + builder.published))
		observation.NativeGUID = "weak:" + hex.EncodeToString(weak[:])
		observation.Problems = append(observation.Problems, "native GUID missing; weak same-indexer fingerprint used")
	}
	if observation.Title == "" {
		observation.Problems = append(observation.Problems, "title missing")
	}
	observation.Facts = normalizeFacts(observation.Fields, observedAt)
	return observation
}

func nativeAttributeGUID(fields []releases.RawField) (string, bool) {
	value := ""
	for _, field := range fields {
		if !strings.EqualFold(strings.TrimSpace(field.Name), "guid") {
			continue
		}
		candidate := strings.TrimSpace(field.Value)
		if candidate == "" || !retrievalIDPattern.MatchString(candidate) {
			continue
		}
		if value != "" && value != candidate {
			return "", true
		}
		value = candidate
	}
	return value, false
}

// fillerID is what some indexers send for a title they could not identify
// (tvdbid 0, imdb 0000000). It belongs to no title, so it is no evidence.
func fillerID(value string) bool {
	value = strings.TrimSpace(value)
	return strings.Trim(strings.TrimPrefix(strings.ToLower(value), "tt"), "0") == ""
}

func normalizeFacts(fields []releases.RawField, observedAt time.Time) []releases.Fact {
	aliases := map[string]string{"tvdbid": "tvdb_id", "tmdbid": "tmdb_id", "tmdb": "tmdb_id", "imdb": "imdb_id", "imdbid": "imdb_id", "tvmazeid": "tvmaze_id", "rageid": "rage_id", "season": "season_number", "episode": "episode", "language": "language", "resolution": "resolution", "size": "size", "group": "group", "subtitle": "subtitle_languages", "subtitles": "subtitle_languages", "subs": "subtitle_languages", "subtitlelanguage": "subtitle_languages", "subtitlelanguages": "subtitle_languages", "subtitle_language": "subtitle_languages", "usenetdate": "usenet_date", "tvairdate": "tv_air_date", "tvtitle": "tv_title", "files": "files", "grabs": "grabs", "comments": "comments"}
	for alias, name := range mediaAliases {
		aliases[alias] = name
	}
	values := make(map[string][]string)
	indices := make(map[string][]int)
	for index, field := range fields {
		attribute := strings.ToLower(strings.TrimSpace(field.Name))
		name, exists := aliases[attribute]
		if !exists || strings.TrimSpace(field.Value) == "" || strings.HasSuffix(name, "_id") && fillerID(field.Value) {
			continue
		}
		// Free Newznab fields that carry their own evidence. Normalize only
		// values we can use safely; invalid values stay unrecorded while the
		// raw field remains preserved.
		switch attribute {
		case "usenetdate":
			parsed, parseErr := parseUsenetDate(field.Value)
			if parseErr != nil {
				continue
			}
			values["usenet_date"] = append(values["usenet_date"], parsed.UTC().Format(time.RFC3339))
			indices["usenet_date"] = append(indices["usenet_date"], index)
			continue
		case "tvairdate":
			parsed, parseErr := parseUsenetDate(field.Value)
			if parseErr != nil {
				continue
			}
			values["tv_air_date"] = append(values["tv_air_date"], parsed.UTC().Format("2006-01-02"))
			indices["tv_air_date"] = append(indices["tv_air_date"], index)
			continue
		case "tvtitle":
			value := strings.TrimSpace(field.Value)
			if value == "" || len(value) > 500 {
				continue
			}
			values["tv_title"] = append(values["tv_title"], value)
			indices["tv_title"] = append(indices["tv_title"], index)
			continue
		case "files", "grabs", "comments":
			number, convErr := strconv.Atoi(strings.TrimSpace(field.Value))
			if convErr != nil || number < 0 {
				continue
			}
			values[name] = append(values[name], strconv.Itoa(number))
			indices[name] = append(indices[name], index)
			continue
		}
		addLanguages := func(target string) {
			for _, canonical := range providerLanguages(field.Value) {
				values[target] = append(values[target], canonical)
				indices[target] = append(indices[target], index)
			}
		}
		if name == "subtitle_languages" || name == "audio_languages" {
			addLanguages(name)
			continue
		}
		// Newznab's language attribute is the audio language list; indexers
		// fill it from the release's MediaInfo (subtitles go in subs). Keep
		// the raw fact and also expose it as audio evidence.
		if attribute == "language" {
			addLanguages("audio_languages")
		}
		// Some indexers put the audio language list in the audio attribute,
		// others the codec with a channel count ("E-AC-3 6").
		if attribute == "audio" {
			if languagesOnly(field.Value) {
				addLanguages("audio_languages")
				continue
			}
			if codec, channels, ok := splitAudioCodecChannels(field.Value); ok {
				values["audio_codec"] = append(values["audio_codec"], canonicalMediaValue("audio_codec", codec))
				indices["audio_codec"] = append(indices["audio_codec"], index)
				values["audio_channels"] = append(values["audio_channels"], channels)
				indices["audio_channels"] = append(indices["audio_channels"], index)
				continue
			}
		}
		value := field.Value
		if _, media := mediaAliases[strings.ToLower(strings.TrimSpace(field.Name))]; media {
			value = canonicalMediaValue(name, value)
		}
		if name == "season_number" {
			if canonical, reliable := canonicalSeasonNumber(value); reliable {
				value = canonical
			}
		} else if name == "resolution" {
			if canonical, reliable := releases.CanonicalResolution(value); reliable {
				value = canonical
			}
		}
		values[name] = append(values[name], value)
		indices[name] = append(indices[name], index)
	}
	if languages := values["audio_languages"]; len(languages) > 0 {
		seen := map[string]bool{}
		keptValues, keptIndices := []string{}, []int{}
		for i, language := range languages {
			if seen[language] {
				continue
			}
			seen[language] = true
			keptValues = append(keptValues, language)
			keptIndices = append(keptIndices, indices["audio_languages"][i])
		}
		values["audio_languages"], indices["audio_languages"] = keptValues, keptIndices
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sortStrings(names)
	facts := make([]releases.Fact, 0, len(names))
	for _, name := range names {
		state := releases.FactObserved
		if distinct(values[name]) > 1 && (strings.HasSuffix(name, "_id") || name == "tv_air_date" || name == "usenet_date") {
			state = releases.FactConflicting
		}
		facts = append(facts, releases.Fact{Name: name, Values: values[name], State: state, EvidenceAt: indices[name], ObservedAt: observedAt.UTC()})
	}
	return facts
}
