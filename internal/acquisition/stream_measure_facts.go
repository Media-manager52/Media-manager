package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/releases"
)

// MeasuredFact names the fact a stream list release carries when its exact
// upload was measured. Its value lists what was read ("ffprobe", "nfo").
const MeasuredFact = "media_measured"

// MeasuredPathFact holds the measured file's path on the AltMount mount, so
// a stream list can tell whether a card plays that very file.
const MeasuredPathFact = "measured_path"

// DVProfileFact and DVCompatibilityFact are a measured Dolby Vision track's
// profile and base-layer compatibility id (0: no HDR10 fallback).
const (
	DVProfileFact       = "dv_profile"
	DVCompatibilityFact = "dv_compatibility"
)

// MeasuredFieldsFact lists the facts a measurement put on a release.
const MeasuredFieldsFact = "media_measured_fields"

// choiceIdentity names the exact indexer upload behind a stream choice, and
// for a series the episode that was prepared from it.
func (s *BrowseService) choiceIdentity(ctx context.Context, token string) (postgres.StreamMeasurementKey, string, bool) {
	s.mu.Lock()
	choice, ok := s.choices[token]
	s.mu.Unlock()
	if !ok {
		var err error
		if choice, ok, err = s.storedChoice(ctx, token); err != nil {
			ok = false
		}
	}
	if !ok || choice.observation.NativeGUID == "" {
		return postgres.StreamMeasurementKey{}, "", false
	}
	return measurementKey(choice), choice.observation.Title, true
}

func measurementKey(choice browseChoice) postgres.StreamMeasurementKey {
	return postgres.StreamMeasurementKey{IntegrationID: choice.integration.ID, NativeGUID: choice.observation.NativeGUID, Part: measurementPart(choice.input)}
}

// measurementPart is the episode a series measurement describes: a season
// pack is one upload holding many files, and each episode file is read on
// its own. Films have no part.
func measurementPart(in BrowseInput) string {
	if in.Kind != catalog.KindSeries || in.Season <= 0 || in.Episode <= 0 {
		return ""
	}
	return fmt.Sprintf("S%02dE%02d", in.Season, in.Episode)
}

// withMeasurements returns the list with each measured upload's facts
// replaced by what was read from the file. Only the exact upload a
// measurement belongs to gets it; a copy of the same release on another
// indexer keeps its own facts. The cached list itself is never changed.
func (s *BrowseService) withMeasurements(ctx context.Context, result BrowseResult) BrowseResult {
	if s.Search == nil || s.Search.Store == nil || len(result.Releases) == 0 {
		return result
	}
	keys := make([]postgres.StreamMeasurementKey, 0, len(result.Releases))
	byRelease := make([]postgres.StreamMeasurementKey, len(result.Releases))
	known := make([]bool, len(result.Releases))
	s.mu.Lock()
	for index, release := range result.Releases {
		choice, ok := s.choices[release.ID]
		if !ok || choice.observation.NativeGUID == "" {
			continue
		}
		key := measurementKey(choice)
		byRelease[index], known[index] = key, true
		keys = append(keys, key)
	}
	s.mu.Unlock()
	if len(keys) == 0 {
		return result
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	measurements, err := s.Search.Store.StreamMeasurements(work, keys)
	if err != nil {
		return result
	}
	// An episode of a season pack whose own file was not read takes the
	// languages of the pack's measured episode: one upload has the same
	// spoken and subtitle languages in every episode.
	var episodes []postgres.StreamMeasurementKey
	for index, key := range byRelease {
		if found, ok := measurements[key]; known[index] && key.Part != "" && (!ok || found.Outcome != "measured") {
			episodes = append(episodes, key)
		}
	}
	uploads := map[postgres.StreamMeasurementKey]postgres.StreamMeasurement{}
	if len(episodes) > 0 {
		if uploads, err = s.Search.Store.StreamUploadMeasurements(work, episodes); err != nil {
			uploads = nil
		}
	}
	if len(measurements) == 0 && len(uploads) == 0 {
		return result
	}
	out := result
	out.Releases = make([]BrowseRelease, len(result.Releases))
	copy(out.Releases, result.Releases)
	for index := range out.Releases {
		if !known[index] {
			continue
		}
		measurement, found := measurements[byRelease[index]]
		inherited := false
		if !found || measurement.Outcome != "measured" {
			// An episode this NZB could not be read from takes its
			// season's languages only from the same NZB.
			own := measurement
			measurement, found = uploads[byRelease[index]]
			if own.Outcome != "" && own.NZBSHA256 != measurement.NZBSHA256 {
				found = false
			}
			inherited = true
		}
		if !found || measurement.Outcome != "measured" {
			continue
		}
		var media MeasuredMedia
		if json.Unmarshal(measurement.Media, &media) != nil || media.Version != MeasuredMediaVersion {
			continue
		}
		if inherited {
			out.Releases[index].Facts = applyPackLanguages(out.Releases[index].Facts, packLanguages(media), measurement.MeasuredAt)
			continue
		}
		out.Releases[index].Facts = applyMeasuredFacts(out.Releases[index].Facts, media, measurement.MeasuredAt)
	}
	return out
}

// applyMeasuredFacts puts measured facts in place of the indexer's and the
// release name's. Languages read from the file always win. Picture and sound
// details only fill gaps, except the resolution, which the file states
// exactly: the indexer often knows more (Dolby Vision, DTS-HD MA, Atmos)
// than the header fields read here.
func applyMeasuredFacts(facts []releases.Fact, media MeasuredMedia, at time.Time) []releases.Fact {
	measured := measuredFacts(media, at)
	// The file's tracks and subtitle files are all known now: a language the
	// name or the indexer suggested is dropped even when the file names none
	// (a file without subtitles must not keep "Sandsynligvis danske
	// undertekster" from its name). The indexer's own "language" attribute
	// about this upload stays as a fallback for untagged tracks.
	replace := map[string]bool{MeasuredFact: true, MeasuredPathFact: true, DVProfileFact: true, DVCompatibilityFact: true, "audio_languages": true, "audio_language_hints": true, "subtitle_languages": true,
		"forced_subtitle_languages": true, "extra_audio_languages": true, "resolution": true}
	for _, fact := range measured {
		if fact.Name == "duration" {
			replace[fact.Name] = true
		}
	}
	if media.DVProfile > 0 {
		// The file's Dolby Vision record is certain; an "HDR" from the
		// name or the indexer would contradict it on the card.
		replace["dynamic_range"] = true
	}
	if _, _, keepIndexer := spokenLanguages(media); !keepIndexer {
		// The indexer's "language" attribute is often just Matroska's
		// default English or the name's language; it only stands in for
		// a track the file and its NFO leave unnamed.
		replace["language"] = true
	}
	have := map[string]bool{}
	out := make([]releases.Fact, 0, len(facts)+len(measured)+1)
	for _, fact := range facts {
		if replace[fact.Name] || fact.Name == MeasuredFieldsFact {
			continue
		}
		if fact.State == releases.FactObserved || fact.State == releases.FactInferred {
			have[fact.Name] = true
		}
		out = append(out, fact)
	}
	var filled []string
	for _, fact := range measured {
		if replace[fact.Name] || !have[fact.Name] {
			out = append(out, fact)
			filled = append(filled, fact.Name)
		}
	}
	// Name what came from the file, so a stream list can take it all away
	// again from a card that plays another upload's file.
	return append(out, releases.Fact{Name: MeasuredFieldsFact, Values: filled, State: releases.FactObserved, ObservedAt: at.UTC()})
}

func measuredFacts(media MeasuredMedia, at time.Time) []releases.Fact {
	at = at.UTC()
	fact := func(name string, values ...string) releases.Fact {
		return releases.Fact{Name: name, Values: values, State: releases.FactObserved, ObservedAt: at}
	}
	sources := []string{"ffprobe"}
	if media.HasNFO {
		sources = append(sources, "nfo")
	}
	out := []releases.Fact{fact(MeasuredFact, sources...)}
	if media.File != "" {
		out = append(out, fact(MeasuredPathFact, media.File))
	}
	spoken, extra, _ := spokenLanguages(media)
	if len(spoken) > 0 {
		out = append(out, fact("audio_languages", spoken...))
	}
	if len(extra) > 0 {
		out = append(out, fact("extra_audio_languages", extra...))
	}
	var full, forced []string
	unknownSubtitles := false
	for _, subtitle := range media.Subtitles {
		switch {
		case subtitle.External:
			// The player is given the video file only; a subtitle file
			// beside it is not something the viewer can pick.
			continue
		case subtitle.Language == "":
			unknownSubtitles = unknownSubtitles || !subtitle.Forced
		case subtitle.Forced:
			forced = appendUnique(forced, subtitle.Language)
		default:
			full = appendUnique(full, subtitle.Language)
		}
	}
	if unknownSubtitles {
		// An untagged embedded track: the upload's NFO names the subtitle
		// languages. Without such a track the NFO cannot add subtitles the
		// file does not hold.
		for _, language := range media.NFOSubtitles {
			full = appendUnique(full, language)
		}
	}
	// No subtitle at all is a fact too: "subtitle_languages" with none
	// would read as unknown, so it is only stated when something exists.
	if len(full) > 0 {
		out = append(out, fact("subtitle_languages", full...))
	}
	if len(forced) > 0 {
		out = append(out, fact("forced_subtitle_languages", forced...))
	}
	if label := measuredResolution(media.Width, media.Height); label != "" {
		out = append(out, fact("resolution", label))
	}
	if media.VideoCodec != "" {
		out = append(out, fact("video_codec", media.VideoCodec))
	}
	if media.DVProfile > 0 {
		out = append(out, fact("dynamic_range", "dolby_vision"), fact(DVProfileFact, strconv.Itoa(media.DVProfile)))
		if media.DVCompatibility != nil {
			out = append(out, fact(DVCompatibilityFact, strconv.Itoa(*media.DVCompatibility)))
		}
	} else if media.DynamicRange == "pq" || media.DynamicRange == "hlg" {
		out = append(out, fact("dynamic_range", map[string]string{"pq": "hdr", "hlg": "hlg"}[media.DynamicRange]))
	}
	if main := mainAudio(media.Audio); main != nil {
		if main.Codec != "" {
			out = append(out, fact("audio_codec", main.Codec))
		}
		if channels := channelLabel(main.Channels); channels != "" {
			out = append(out, fact("audio_channels", channels))
		}
	}
	if media.DurationSeconds >= 60 {
		out = append(out, fact("duration", strconv.Itoa(int(media.DurationSeconds/60+0.5))))
	}
	return out
}

// spokenLanguages are the languages of the programme's own audio tracks,
// the default track first, and of its extra tracks (commentary, audio
// description). keepIndexer reports whether the indexer's own language
// attribute may still stand in: only when a track is unnamed and the
// upload's NFO names nothing either.
func spokenLanguages(media MeasuredMedia) (spoken, extra []string, keepIndexer bool) {
	unknownSpoken := false
	for _, track := range orderedAudio(media.Audio) {
		switch {
		case track.Extra:
			extra = appendUnique(extra, track.Language)
		case track.Language == "":
			unknownSpoken = true
		default:
			spoken = appendUnique(spoken, track.Language)
		}
	}
	switch {
	case unknownSpoken:
		// An untagged track: the NFO that came with the upload names the
		// audio languages.
		for _, language := range media.NFOAudio {
			spoken = appendUnique(spoken, language)
		}
		return spoken, extra, len(media.NFOAudio) == 0
	case len(spoken) == 1 && spoken[0] == "en" && len(media.NFOAudio) > 0 && !containsString(media.NFOAudio, "en"):
		// Matroska calls a track without a language element English, so a
		// lone "English" track is doubtful when the upload's own NFO names
		// only other audio languages. Neither source is then trusted.
		return nil, extra, false
	}
	return spoken, extra, false
}

// orderedAudio lists the default track first, as players pick it.
func orderedAudio(tracks []MeasuredAudio) []MeasuredAudio {
	out := make([]MeasuredAudio, 0, len(tracks))
	for _, track := range tracks {
		if track.Default {
			out = append(out, track)
		}
	}
	for _, track := range tracks {
		if !track.Default {
			out = append(out, track)
		}
	}
	return out
}

func mainAudio(tracks []MeasuredAudio) *MeasuredAudio {
	ordered := orderedAudio(tracks)
	for index := range ordered {
		if !ordered[index].Extra {
			return &ordered[index]
		}
	}
	return nil
}

func containsString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}

func appendUnique(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

// measuredResolution names the picture by its width as well as its height:
// a 3840x1600 widescreen film is 2160p, not 1440p.
func measuredResolution(width, height int) string {
	switch {
	case width >= 3200 || height >= 2000:
		return "2160p"
	case width >= 2200 || height >= 1300:
		return "1440p"
	case width >= 1700 || height >= 1000:
		return "1080p"
	case width >= 1100 || height >= 700:
		return "720p"
	case width >= 700 || height >= 540:
		return "576p"
	case width > 0:
		return "480p"
	}
	return ""
}

// channelLabel uses the indexers' own wording ("6 channels"), which stream
// cards turn into "5.1". Only the layouts cards name are given.
func channelLabel(channels int) string {
	switch channels {
	case 1, 2, 6, 8:
		return strconv.Itoa(channels) + " channels"
	}
	return ""
}

// packLanguages keeps what one measured episode says about every episode of
// its season pack: the spoken and subtitle languages (and the file it was
// read from, so the addon knows the upload). Length, picture and the rest
// belong to that one file.
func packLanguages(media MeasuredMedia) MeasuredMedia {
	return MeasuredMedia{Version: media.Version, File: media.File, Audio: media.Audio, Subtitles: media.Subtitles,
		NFOAudio: media.NFOAudio, NFOSubtitles: media.NFOSubtitles, HasNFO: media.HasNFO}
}

// packLanguageFacts are what one measured episode states for the other
// episodes of its season pack.
var packLanguageFacts = map[string]bool{MeasuredFact: true, MeasuredPathFact: true, "audio_languages": true,
	"subtitle_languages": true, "forced_subtitle_languages": true, "extra_audio_languages": true}

// applyPackLanguages puts the measured episode's languages on another episode
// of the same season pack. Only languages: the episode's own resolution,
// sound and length stay as the indexer or the name state them.
func applyPackLanguages(facts []releases.Fact, media MeasuredMedia, at time.Time) []releases.Fact {
	replace := map[string]bool{"audio_language_hints": true}
	var measured []releases.Fact
	for name := range packLanguageFacts {
		replace[name] = true
	}
	for _, fact := range measuredFacts(media, at) {
		if packLanguageFacts[fact.Name] {
			measured = append(measured, fact)
		}
	}
	if _, _, keepIndexer := spokenLanguages(media); !keepIndexer {
		replace["language"] = true
	}
	out := make([]releases.Fact, 0, len(facts)+len(measured))
	for _, fact := range facts {
		if !replace[fact.Name] {
			out = append(out, fact)
		}
	}
	return append(out, measured...)
}
