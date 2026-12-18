package mediainfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/media-manager/media-manager/internal/library"
)

const (
	SchemaVersion  = 1
	defaultTimeout = 30 * time.Second
	// cueSampleTimeout allows a cold AltMount read of a few short windows,
	// measured at up to about a minute on production files.
	cueSampleTimeout = 90 * time.Second
	defaultMaxOutput = 1 << 20
	maxTracks        = 512
)

var ErrOutputLimit = errors.New("media-info output exceeded its limit")

// ErrNoVideoTrack identifies a successfully parsed media document with no
// video. It is distinct from an unavailable or inconclusive inspection.
var ErrNoVideoTrack = errors.New("media-info has no video track")

// ErrEncryptedVideo identifies explicit protected-video evidence with no
// usable codec, rather than an inconclusive probe or an arbitrary missing codec.
var ErrEncryptedVideo = errors.New("media-info video has an unsupported encrypted codec tag")

// ErrZeroFilledOutput reports a file whose opening bytes are all zero. No
// media container starts that way (Matroska, MP4, AVI and MPEG-TS all open
// with signature bytes); it is the trace of AltMount zero-filling Usenet
// articles that no provider has, so the release itself is incomplete.
var ErrZeroFilledOutput = errors.New("media file starts with zero-filled bytes; the release is missing its opening articles")

// ErrInvalidContainer reports a file ffprobe read to the end of its attempt
// and rejected as not being a media container ("Invalid data found when
// processing input", for example an MP4 without its moov atom). The file was
// readable, so this is the release's content, not the mount: no player can
// open it either. A read error (EIO from AltMount) is not this error.
var ErrInvalidContainer = errors.New("ffprobe found no valid media container; the file cannot be played")

// ErrSourceUnresponsive reports a media file that did not answer opening or
// reading within the probe timeout, for example a read blocked inside the
// AltMount FUSE mount. It says nothing about the release: the inspection is
// retried later and nothing is excluded.
var ErrSourceUnresponsive = errors.New("media file did not respond in time")

const zeroFillProbeBytes = 64 << 10

type Evidence struct {
	SchemaVersion   int            `json:"schema_version"`
	ContainerNames  []string       `json:"container_names"`
	DurationSeconds *float64       `json:"duration_seconds,omitempty"`
	VideoTracks     []Track        `json:"video_tracks"`
	AudioTracks     []Track        `json:"audio_tracks"`
	SubtitleTracks  []Track        `json:"subtitle_tracks"`
	Facts           map[string]any `json:"facts"`
}

type Track struct {
	Index             int    `json:"index"`
	Codec             string `json:"codec"`
	Width             int    `json:"width,omitempty"`
	Height            int    `json:"height,omitempty"`
	Channels          int    `json:"channels,omitempty"`
	ChannelLayout     string `json:"channel_layout,omitempty"`
	Language          string `json:"language,omitempty"`
	CanonicalLanguage string `json:"canonical_language,omitempty"`
	Title             string `json:"title,omitempty"`
	ColorTransfer     string `json:"color_transfer,omitempty"`
	ColorPrimaries    string `json:"color_primaries,omitempty"`
	ColorSpace        string `json:"color_space,omitempty"`
	Default           bool   `json:"default,omitempty"`
	Forced            *bool  `json:"forced,omitempty"`
	HearingImpaired   *bool  `json:"hearing_impaired,omitempty"`
	// Comment and VisualImpaired mark commentary and audio-description
	// tracks, which are not the programme's spoken language.
	Comment        bool `json:"comment,omitempty"`
	VisualImpaired bool `json:"visual_impaired,omitempty"`
	// AttachedPic marks cover art stored as a video stream; it is not the
	// picture that plays.
	AttachedPic bool `json:"attached_pic,omitempty"`
	// DVProfile is the Dolby Vision profile of a video track (0 = none).
	// DVCompatibility is its base-layer signal compatibility id: 0 means
	// no HDR10/SDR/HLG fallback (profile 5), so only Dolby Vision players
	// show the right colours.
	DVProfile       int  `json:"dv_profile,omitempty"`
	DVCompatibility *int `json:"dv_compatibility,omitempty"`
}

type Probe struct {
	Executable string
	Timeout    time.Duration
	MaxOutput  int
}

func NewProbe() *Probe {
	return &Probe{Executable: "ffprobe", Timeout: defaultTimeout, MaxOutput: defaultMaxOutput}
}

func (probe *Probe) Inspect(ctx context.Context, path string) (Evidence, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return Evidence{}, errors.New("media-info path must be absolute")
	}
	info, err := os.Lstat(clean)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return Evidence{}, errors.New("media-info source is not a regular file")
	}
	return probe.inspect(ctx, clean, nil)
}

// InspectWithin opens the media through os.Root and passes only that already
// contained file descriptor to ffprobe. It cannot follow a relative path or a
// symlink outside the authorized completed-job root.
func (probe *Probe) InspectWithin(ctx context.Context, rootPath, relative string) (Evidence, error) {
	if !filepath.IsAbs(rootPath) || filepath.Clean(rootPath) != rootPath {
		return Evidence{}, errors.New("media-info root must be an absolute clean path")
	}
	clean, err := library.ValidateRelative(filepath.Clean(relative))
	if err != nil || clean != relative {
		return Evidence{}, errors.New("media-info relative path is unsafe")
	}
	opened, err := probe.openWithin(ctx, rootPath, clean)
	if err != nil {
		return Evidence{}, err
	}
	defer opened.close()
	if opened.zeroFilled {
		return Evidence{}, ErrZeroFilledOutput
	}
	return probe.inspect(ctx, "/proc/self/fd/3", []*os.File{opened.file})
}
