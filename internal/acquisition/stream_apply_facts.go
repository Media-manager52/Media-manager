package acquisition

import (
	"strconv"
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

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
	replace := map[string]bool{"pack_languages": true, "program_audio": true, MeasuredFact: true, MeasuredPathFact: true, DVProfileFact: true, DVCompatibilityFact: true, "audio_languages": true, "audio_language_hints": true, "subtitle_languages": true,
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
	verdict := "unknown"
	if danish, known := media.TrackVerdict(); danish {
		verdict = "danish"
	} else if known {
		verdict = "other"
	}
	out = append(out, fact("program_audio", verdict))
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
