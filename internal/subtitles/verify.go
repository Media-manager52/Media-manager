package subtitles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/mediainfo"
)

type Asset struct {
	ID           uuid.UUID `json:"id"`
	RelativePath string    `json:"relative_path"`
	Size         int64     `json:"size_bytes"`
}

type Probe interface {
	InspectWithin(context.Context, string, string) (mediainfo.Evidence, error)
	CountSubtitleCues(ctx context.Context, rootPath, relative string, streamIndex int, starts []float64, windowSeconds float64) ([]int, error)
}

type LanguageEvidence struct {
	Kind            string `json:"kind"`
	RawValue        string `json:"raw_value,omitempty"`
	Canonical       string `json:"canonical,omitempty"`
	Source          string `json:"source"`
	TrackIndex      *int   `json:"track_index,omitempty"`
	RelativePath    string `json:"relative_path,omitempty"`
	Forced          *bool  `json:"forced,omitempty"`
	HearingImpaired *bool  `json:"hearing_impaired,omitempty"`
	// FullDialogue is set only for a track flagged forced whose content was
	// checked. DialogueCues is empty when the result comes from an earlier
	// file of the same release.
	FullDialogue *bool `json:"full_dialogue,omitempty"`
	DialogueCues []int `json:"dialogue_cues,omitempty"`
}

type Companion struct {
	VideoAssetID    uuid.UUID `json:"video_asset_id"`
	SubtitleAssetID uuid.UUID `json:"subtitle_asset_id"`
	RelativePath    string    `json:"relative_path"`
	Language        string    `json:"language"`
	RawLanguage     string    `json:"raw_language"`
	Forced          *bool     `json:"forced,omitempty"`
	HearingImpaired *bool     `json:"hearing_impaired,omitempty"`
}

type VideoEvidence struct {
	AssetID           uuid.UUID          `json:"asset_id"`
	RelativePath      string             `json:"relative_path"`
	MediaInfo         mediainfo.Evidence `json:"media_info"`
	Languages         []LanguageEvidence `json:"languages"`
	ObservedLanguages []string           `json:"observed_languages"`
	// AudioLanguages lists the canonical audio-track languages. A required
	// language is satisfied by a subtitle or an audio track in that language.
	AudioLanguages  []string `json:"audio_languages"`
	MissingRequired []string `json:"missing_required"`
}

type Verification struct {
	SchemaVersion      int             `json:"schema_version"`
	Status             string          `json:"status"`
	RequiredLanguages  []string        `json:"required_languages"`
	RequiredAudio      []string        `json:"required_audio_languages"`
	PreferredLanguages []string        `json:"preferred_languages"`
	ObservedLanguages  []string        `json:"observed_languages"`
	Videos             []VideoEvidence `json:"videos"`
	Companions         []Companion     `json:"managed_companions"`
	FailureReasons     []string        `json:"failure_reasons"`
}

var subtitleExtensions = map[string]bool{
	".ass": true, ".idx": true, ".srt": true, ".ssa": true, ".sub": true, ".vtt": true,
}

const (
	maxInventoryAssets = 20000
	maxSelectedVideos  = 256
	verificationLimit  = 5 * time.Minute
)

func Verify(ctx context.Context, authorizedRoot string, selectedVideos, inventory []Asset, policy Policy, probe Probe) (Verification, error) {
	result := Verification{SchemaVersion: 1, Status: "verified", RequiredLanguages: append([]string(nil), policy.Required...), RequiredAudio: append([]string{}, policy.RequiredAudio...), PreferredLanguages: append([]string(nil), policy.Preferred...), Videos: []VideoEvidence{}, Companions: []Companion{}, FailureReasons: []string{}}
	if probe == nil || !filepath.IsAbs(authorizedRoot) || filepath.Clean(authorizedRoot) != authorizedRoot || len(selectedVideos) == 0 || len(selectedVideos) > maxSelectedVideos || len(inventory) == 0 || len(inventory) > maxInventoryAssets {
		return Verification{}, errors.New("subtitle verification is not safely configured")
	}
	verificationContext, cancel := context.WithTimeout(ctx, verificationLimit)
	defer cancel()
	all := make(map[uuid.UUID]Asset, len(inventory))
	for _, asset := range inventory {
		if asset.ID == (uuid.UUID{}) || asset.Size <= 0 {
			return Verification{}, errors.New("subtitle verification inventory is invalid")
		}
		clean, err := library.ValidateRelative(filepath.Clean(asset.RelativePath))
		if err != nil || clean != asset.RelativePath {
			return Verification{}, errors.New("subtitle verification inventory path is unsafe")
		}
		all[asset.ID] = asset
	}
	root, err := os.OpenRoot(authorizedRoot)
	if err != nil {
		return Verification{}, errors.New("authorized AltMount output is unavailable")
	}
	defer root.Close()
	for _, asset := range inventory {
		info, statErr := root.Lstat(asset.RelativePath)
		if statErr != nil || !info.Mode().IsRegular() || info.Size() != asset.Size {
			return Verification{}, errors.New("authorized AltMount inventory changed before inspection")
		}
	}

	selected := make(map[uuid.UUID]Asset, len(selectedVideos))
	for _, video := range selectedVideos {
		persisted, exists := all[video.ID]
		if !exists || persisted.RelativePath != video.RelativePath || persisted.Size != video.Size {
			return Verification{}, errors.New("selected video is outside the frozen AltMount inventory")
		}
		selected[video.ID] = persisted
	}
	pairs := pairSidecars(selectedVideos, inventory)
	observedAll := map[string]bool{}
	dialogue := dialogueSampler{probe: probe, root: authorizedRoot, sampled: map[dialogueKey]*dialogueSample{}}
	for _, video := range selectedVideos {
		evidence, probeErr := probe.InspectWithin(verificationContext, authorizedRoot, video.RelativePath)
		if probeErr != nil {
			return Verification{}, fmt.Errorf("bounded media-info inspection failed for %s: %w", video.RelativePath, probeErr)
		}
		entry := VideoEvidence{AssetID: video.ID, RelativePath: video.RelativePath, MediaInfo: evidence, Languages: []LanguageEvidence{}, ObservedLanguages: []string{}, AudioLanguages: []string{}, MissingRequired: []string{}}
		audio := map[string]bool{}
		untaggedAudio := false
		for _, track := range evidence.AudioTracks {
			// A commentary or audio-description track is not the film's
			// dialogue in that language, so it is no evidence either way.
			if commentaryTrack(track.Title) {
				continue
			}
			// "und" is the standard tag for an undetermined language.
			if track.CanonicalLanguage != "" && track.CanonicalLanguage != "und" {
				audio[track.CanonicalLanguage] = true
			} else {
				untaggedAudio = true
			}
		}
		entry.AudioLanguages = sortedKeys(audio)
		observed := map[string]bool{}
		fullSubtitles := map[string]bool{}
		flaggedForced := map[string]flaggedTrack{}
		for _, track := range evidence.SubtitleTracks {
			if track.CanonicalLanguage == "" {
				continue
			}
			index := track.Index
			forced := explicitTrue(track.Forced, hasExactTag(track.Title, "forced"))
			hearing := explicitTrue(track.HearingImpaired, hasExactTag(track.Title, "sdh") || hasHearingImpairedTag(track.Title))
			entry.Languages = append(entry.Languages, LanguageEvidence{Kind: "embedded", RawValue: track.Language, Canonical: track.CanonicalLanguage, Source: "stream_language", TrackIndex: &index, Forced: forced, HearingImpaired: hearing})
			observed[track.CanonicalLanguage], observedAll[track.CanonicalLanguage] = true, true
			if commentaryTrack(track.Title) {
				// Commentary subtitles translate the commentary, not the film.
				continue
			}
			if forced == nil || !*forced {
				fullSubtitles[track.CanonicalLanguage] = true
			} else if _, seen := flaggedForced[track.CanonicalLanguage]; !seen && !hasExactTag(track.Title, "forced") {
				flaggedForced[track.CanonicalLanguage] = flaggedTrack{index: track.Index, codec: track.Codec, evidence: len(entry.Languages) - 1}
			}
		}
		for _, sidecar := range pairs[video.ID] {
			entry.Languages = append(entry.Languages, LanguageEvidence{Kind: "external", RawValue: sidecar.RawLanguage, Canonical: sidecar.Language, Source: "filename_tag", RelativePath: sidecar.RelativePath, Forced: sidecar.Forced, HearingImpaired: sidecar.HearingImpaired})
			if sidecar.Language != "" {
				observed[sidecar.Language], observedAll[sidecar.Language] = true, true
				if sidecar.Forced == nil || !*sidecar.Forced {
					fullSubtitles[sidecar.Language] = true
				}
				result.Companions = append(result.Companions, sidecar)
			}
		}
		entry.ObservedLanguages = sortedKeys(observed)
		for _, required := range policy.Required {
			// Forced tracks only translate selected dialogue. Retain their
			// evidence and companions, but require a full subtitle or audio.
			// Some releases set the forced flag on their complete track so that
			// players show it by default, so a flag alone is checked against
			// the track's content; a track named "forced" is taken at its word.
			full := fullSubtitles[required]
			if track, flagged := flaggedForced[required]; flagged && !full && !audio[required] {
				var sampleErr error
				if full, sampleErr = dialogue.check(verificationContext, video.RelativePath, required, track, evidence.DurationSeconds, &entry.Languages[track.evidence]); sampleErr != nil {
					return Verification{}, fmt.Errorf("bounded subtitle sample failed for %s: %w", video.RelativePath, sampleErr)
				}
			}
			if !full && !audio[required] {
				entry.MissingRequired = append(entry.MissingRequired, required)
				result.FailureReasons = append(result.FailureReasons, fmt.Sprintf("%s has no verified full %s subtitle or audio track", video.RelativePath, required))
			}
		}
		for _, required := range policy.RequiredAudio {
			// An untagged audio track is the title's original audio.
			if !audio[required] && !(untaggedAudio && required == policy.OriginalLanguage) {
				entry.MissingRequired = append(entry.MissingRequired, "audio:"+required)
				result.FailureReasons = append(result.FailureReasons, fmt.Sprintf("%s has no verified %s audio track", video.RelativePath, required))
			}
		}
		result.Videos = append(result.Videos, entry)
	}
	result.ObservedLanguages = sortedKeys(observedAll)
	if len(result.FailureReasons) > 0 {
		result.Status = "unverified"
	}
	sort.Slice(result.Companions, func(i, j int) bool {
		if result.Companions[i].VideoAssetID == result.Companions[j].VideoAssetID {
			return result.Companions[i].RelativePath < result.Companions[j].RelativePath
		}
		return result.Companions[i].VideoAssetID.String() < result.Companions[j].VideoAssetID.String()
	})
	return result, nil
}
