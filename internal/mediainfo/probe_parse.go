package mediainfo

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/media-manager/media-manager/internal/languages"
)

type rawDocument struct {
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
	} `json:"format"`
	Streams      []rawStream     `json:"streams"`
	Programs     json.RawMessage `json:"programs"`
	StreamGroups json.RawMessage `json:"stream_groups"`
}

type rawStream struct {
	Index          int    `json:"index"`
	Type           string `json:"codec_type"`
	Codec          string `json:"codec_name"`
	CodecTag       string `json:"codec_tag_string"`
	Width          int    `json:"width"`
	Height         int    `json:"height"`
	Channels       int    `json:"channels"`
	ChannelLayout  string `json:"channel_layout"`
	ColorTransfer  string `json:"color_transfer"`
	ColorPrimaries string `json:"color_primaries"`
	ColorSpace     string `json:"color_space"`
	Tags           struct {
		Language string `json:"language"`
		Title    string `json:"title"`
	} `json:"tags"`
	Disposition struct {
		Default         int `json:"default"`
		Forced          int `json:"forced"`
		HearingImpaired int `json:"hearing_impaired"`
		Comment         int `json:"comment"`
		VisualImpaired  int `json:"visual_impaired"`
		AttachedPic     int `json:"attached_pic"`
	} `json:"disposition"`
	SideDataList json.RawMessage `json:"side_data_list"`
}

func Parse(body []byte) (Evidence, error) {
	if len(body) == 0 || len(body) > defaultMaxOutput {
		return Evidence{}, errors.New("invalid media-info document size")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var raw rawDocument
	if err := decoder.Decode(&raw); err != nil {
		return Evidence{}, errors.New("invalid media-info document")
	}
	if len(raw.Streams) == 0 || len(raw.Streams) > maxTracks {
		return Evidence{}, errors.New("invalid media-info track count")
	}
	result := Evidence{SchemaVersion: SchemaVersion, ContainerNames: normalizedList(strings.Split(raw.Format.Name, ","), 16, 64), VideoTracks: []Track{}, AudioTracks: []Track{}, SubtitleTracks: []Track{}, Facts: map[string]any{}}
	if len(result.ContainerNames) == 0 {
		return Evidence{}, errors.New("media-info container is unavailable")
	}
	if duration, err := strconv.ParseFloat(strings.TrimSpace(raw.Format.Duration), 64); err == nil && !math.IsNaN(duration) && !math.IsInf(duration, 0) && duration >= 0 && duration <= 7*24*60*60 {
		result.DurationSeconds = &duration
	}
	for _, stream := range raw.Streams {
		if stream.Type == "video" && strings.TrimSpace(stream.Codec) == "" && strings.EqualFold(strings.TrimSpace(stream.CodecTag), "encv") {
			return Evidence{}, ErrEncryptedVideo
		}
		if stream.Type != "video" && stream.Type != "audio" && stream.Type != "subtitle" {
			continue // data and attachment streams carry no playback evidence
		}
		track, err := normalizeTrack(stream)
		if err != nil {
			if stream.Type == "subtitle" {
				// A subtitle track ffprobe cannot identify can never satisfy a
				// language requirement, but it does not make the file unplayable.
				continue
			}
			return Evidence{}, err
		}
		switch stream.Type {
		case "video":
			if track.Width < 1 || track.Width > 32768 || track.Height < 1 || track.Height > 32768 {
				return Evidence{}, errors.New("invalid video dimensions")
			}
			result.VideoTracks = append(result.VideoTracks, track)
		case "audio":
			if track.Channels < 1 || track.Channels > 128 {
				return Evidence{}, errors.New("invalid audio channel count")
			}
			result.AudioTracks = append(result.AudioTracks, track)
		case "subtitle":
			result.SubtitleTracks = append(result.SubtitleTracks, track)
		default:
			continue
		}
	}
	if !hasProgrammeVideo(result.VideoTracks) {
		// No video, or only cover art (an audio file with a poster).
		return Evidence{}, ErrNoVideoTrack
	}
	result.Facts = deriveFacts(result)
	return result, nil
}

func normalizeTrack(stream rawStream) (Track, error) {
	if stream.Index < 0 || stream.Index > 100000 {
		return Track{}, errors.New("invalid media-info track index")
	}
	codec := normalizedToken(stream.Codec, 64)
	if codec == "" {
		return Track{}, errors.New("media-info track codec is unavailable")
	}
	profile, compatibility := dolbyVision(stream)
	rawLanguage := normalizedText(stream.Tags.Language, 32)
	canonicalLanguage, _ := languages.Canonical(rawLanguage)
	return Track{
		Index: stream.Index, Codec: codec, Width: stream.Width, Height: stream.Height,
		Channels: stream.Channels, ChannelLayout: normalizedToken(stream.ChannelLayout, 64),
		Language: rawLanguage, CanonicalLanguage: canonicalLanguage, Title: normalizedText(stream.Tags.Title, 200),
		ColorTransfer: normalizedToken(stream.ColorTransfer, 64), ColorPrimaries: normalizedToken(stream.ColorPrimaries, 64),
		ColorSpace: normalizedToken(stream.ColorSpace, 64), Default: stream.Disposition.Default == 1,
		Forced: explicitDisposition(stream.Disposition.Forced), HearingImpaired: explicitDisposition(stream.Disposition.HearingImpaired),
		Comment: stream.Disposition.Comment == 1, VisualImpaired: stream.Disposition.VisualImpaired == 1,
		AttachedPic: stream.Disposition.AttachedPic == 1 || stream.Type == "video" && coverArtCodecs[codec],
		DVProfile:   profile, DVCompatibility: compatibility,
	}, nil
}

// dolbyVision reads a video track's Dolby Vision configuration record.
// Anything unreadable counts as no record: the side data is diagnostic.
func dolbyVision(stream rawStream) (int, *int) {
	if stream.Type != "video" || len(stream.SideDataList) == 0 {
		return 0, nil
	}
	var records []struct {
		Profile       *int `json:"dv_profile"`
		Compatibility *int `json:"dv_bl_signal_compatibility_id"`
	}
	if json.Unmarshal(stream.SideDataList, &records) != nil {
		return 0, nil
	}
	for _, record := range records {
		if record.Profile != nil && *record.Profile > 0 && *record.Profile < 32 {
			if record.Compatibility != nil && (*record.Compatibility < 0 || *record.Compatibility > 15) {
				return *record.Profile, nil
			}
			return *record.Profile, record.Compatibility
		}
	}
	return 0, nil
}
