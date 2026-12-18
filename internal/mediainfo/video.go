package mediainfo

import (
	"strconv"
	"strings"
)

func deriveFacts(evidence Evidence) map[string]any {
	facts := map[string]any{"container": evidence.ContainerNames[0]}
	primary := PrimaryVideo(evidence.VideoTracks)
	facts["resolution"] = resolutionLabel(primary.Height)
	facts["video_codec"] = primary.Codec
	if dynamicRange := dynamicRangeLabel(primary.ColorTransfer); dynamicRange != "" {
		facts["dynamic_range"] = dynamicRange
	}
	facts["audio_codecs"] = trackValues(evidence.AudioTracks, func(track Track) string { return track.Codec })
	facts["audio_languages"] = trackValues(evidence.AudioTracks, func(track Track) string { return track.CanonicalLanguage })
	facts["subtitle_languages"] = trackValues(evidence.SubtitleTracks, func(track Track) string { return track.CanonicalLanguage })
	return facts
}

// coverArtCodecs are still-image codecs: a video stream using one is cover
// art (a 3840x2160 PNG poster in a 1080p file), not the programme.
// Motion JPEG can be real video, so it counts as cover art only when
// ffprobe flags the stream as an attached picture.
var coverArtCodecs = map[string]bool{"png": true, "jpeg": true, "bmp": true, "gif": true, "webp": true}

func hasProgrammeVideo(tracks []Track) bool {
	for _, track := range tracks {
		if !track.AttachedPic && !coverArtCodecs[track.Codec] {
			return true
		}
	}
	return false
}

// PrimaryVideo is the largest video track that is not cover art, or the
// first track when every one is.
func PrimaryVideo(tracks []Track) Track {
	var primary Track
	found := false
	for _, track := range tracks {
		if track.AttachedPic || coverArtCodecs[track.Codec] {
			continue
		}
		if !found || track.Width*track.Height > primary.Width*primary.Height {
			primary, found = track, true
		}
	}
	if !found && len(tracks) > 0 {
		primary = tracks[0]
	}
	return primary
}

func resolutionLabel(height int) string {
	switch {
	case height >= 2160:
		return "2160p"
	case height >= 1440:
		return "1440p"
	case height >= 1080:
		return "1080p"
	case height >= 720:
		return "720p"
	case height >= 576:
		return "576p"
	case height >= 480:
		return "480p"
	default:
		return strconv.Itoa(height) + "p"
	}
}

func dynamicRangeLabel(transfer string) string {
	switch strings.ToLower(transfer) {
	case "smpte2084":
		return "pq"
	case "arib-std-b67":
		return "hlg"
	default:
		return ""
	}
}
