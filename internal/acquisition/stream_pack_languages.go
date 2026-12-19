package acquisition

import (
	"time"

	"github.com/media-manager/media-manager/internal/releases"
)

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
var packLanguageFacts = map[string]bool{"program_audio": true, MeasuredFact: true, MeasuredPathFact: true, "audio_languages": true,
	"subtitle_languages": true, "forced_subtitle_languages": true, "extra_audio_languages": true}

// applyPackLanguages puts the measured episode's languages on another episode
// of the same season pack. Only languages: the episode's own resolution,
// sound and length stay as the indexer or the name state them.
func applyPackLanguages(facts []releases.Fact, media MeasuredMedia, at time.Time) []releases.Fact {
	replace := map[string]bool{"audio_language_hints": true, "pack_languages": true}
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
	out = append(out, releases.Fact{Name: "pack_languages", Values: []string{"inherited"}, State: releases.FactObserved, ObservedAt: at.UTC()})
	return append(out, measured...)
}
