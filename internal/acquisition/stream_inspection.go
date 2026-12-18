package acquisition

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/mediainfo"
)

// inspectPrepared reads the prepared file's tracks. A file AltMount has just
// registered can take a moment to appear on the FUSE mount.
func (p *StreamPreparer) inspectPrepared(ctx context.Context, root, relative string) (mediainfo.Evidence, error) {
	var evidence mediainfo.Evidence
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return evidence, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		evidence, err = p.MediaProbe.InspectWithin(ctx, root, relative)
		// A verdict on the file, or a mount that does not answer at all,
		// is final for this preparation.
		if err == nil || definitiveMediaError(err) || errors.Is(err, mediainfo.ErrSourceUnresponsive) || ctx.Err() != nil {
			return evidence, err
		}
	}
	return evidence, err
}

// definitiveMediaError is a read that says something about the upload
// itself: no playable video, missing opening articles, an encrypted or
// broken container. Anything else (a timeout, a missing mount) is retried.
func definitiveMediaError(err error) bool {
	return errors.Is(err, mediainfo.ErrNoVideoTrack) || errors.Is(err, mediainfo.ErrEncryptedVideo) ||
		errors.Is(err, mediainfo.ErrInvalidContainer) || errors.Is(err, mediainfo.ErrZeroFilledOutput)
}

// measuredFromEvidence turns ffprobe's tracks into the stored description.
func measuredFromEvidence(evidence mediainfo.Evidence, file string) MeasuredMedia {
	media := MeasuredMedia{Version: MeasuredMediaVersion, File: file, Audio: []MeasuredAudio{}, Subtitles: []MeasuredSubtitle{}}
	if evidence.DurationSeconds != nil {
		media.DurationSeconds = *evidence.DurationSeconds
	}
	if len(evidence.VideoTracks) > 0 {
		video := mediainfo.PrimaryVideo(evidence.VideoTracks)
		media.Width, media.Height, media.VideoCodec = video.Width, video.Height, video.Codec
		media.DVProfile, media.DVCompatibility = video.DVProfile, video.DVCompatibility
		switch strings.ToLower(video.ColorTransfer) {
		case "smpte2084":
			media.DynamicRange = "pq"
		case "arib-std-b67":
			media.DynamicRange = "hlg"
		}
	}
	for _, track := range evidence.AudioTracks {
		media.Audio = append(media.Audio, MeasuredAudio{
			Language: trackLanguage(track), Codec: track.Codec, Channels: track.Channels, Title: track.Title,
			Default: track.Default, Extra: track.Comment || track.VisualImpaired || extraAudioTitle.MatchString(track.Title),
		})
	}
	for _, track := range evidence.SubtitleTracks {
		forced := track.Forced != nil && *track.Forced || forcedTitle.MatchString(track.Title)
		hearing := track.HearingImpaired != nil && *track.HearingImpaired || hearingTitle.MatchString(track.Title)
		media.Subtitles = append(media.Subtitles, MeasuredSubtitle{Language: trackLanguage(track), Forced: forced, HearingImpaired: hearing, Title: track.Title})
	}
	return media
}
