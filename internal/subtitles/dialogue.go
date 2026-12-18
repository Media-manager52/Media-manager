package subtitles

import (
	"context"
	"math"
	"strings"
)

const (
	// Each sampled file costs a few short reads. Verification has one shared
	// time limit, so a season pack samples its first files and the remaining
	// files of the same release, with the same track layout, follow them.
	maxDialogueSamples   = 2
	dialogueWindow       = 60.0
	minDialogueDuration  = 240.0
	textCuesPerWindow    = 3
	bitmapCuesPerWindow  = 6
	activeDialogueWindow = 2
)

var dialoguePositions = []float64{0.20, 0.50, 0.75}

type flaggedTrack struct {
	index    int
	codec    string
	evidence int
}

type dialogueKey struct {
	language string
	index    int
}

type dialogueSample struct {
	count int
	full  bool
}

type dialogueSampler struct {
	probe   Probe
	root    string
	sampled map[dialogueKey]*dialogueSample
}

// check reports whether a track flagged forced carries running dialogue, and
// records the answer on the track's evidence. A track that cannot be judged
// does not count as full.
func (sampler dialogueSampler) check(ctx context.Context, relative, language string, track flaggedTrack, duration *float64, evidence *LanguageEvidence) (bool, error) {
	key := dialogueKey{language: language, index: track.index}
	state := sampler.sampled[key]
	if state == nil {
		state = &dialogueSample{full: true}
		sampler.sampled[key] = state
	}
	if state.count >= maxDialogueSamples {
		full := state.full
		evidence.FullDialogue = &full
		return full, nil
	}
	state.count++
	full := false
	if duration != nil && *duration >= minDialogueDuration {
		starts := make([]float64, 0, len(dialoguePositions))
		for _, position := range dialoguePositions {
			starts = append(starts, math.Floor(*duration*position))
		}
		cues, err := sampler.probe.CountSubtitleCues(ctx, sampler.root, relative, track.index, starts, dialogueWindow)
		if err != nil {
			return false, err
		}
		evidence.DialogueCues = cues
		full = runningDialogue(track.codec, cues)
	}
	state.full = state.full && full
	evidence.FullDialogue = &full
	return full, nil
}

// runningDialogue separates a complete track from a real forced track.
// Measured on production files, complete Danish tracks had 3-24 cues in every
// 60-second window and real forced tracks had none. Bitmap subtitles use one
// packet to show a line and one to clear it, so they need twice the packets.
func runningDialogue(codec string, cues []int) bool {
	needed := textCuesPerWindow
	switch strings.ToLower(codec) {
	case "hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub":
		needed = bitmapCuesPerWindow
	}
	active := 0
	for _, count := range cues {
		if count >= needed {
			active++
		}
	}
	return active >= activeDialogueWindow
}
