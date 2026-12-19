package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/postgres"
)

// After AltMount has prepared an upload for a viewer, Media Manager reads the
// prepared file's tracks with ffprobe. Only the start of the file is read
// (the Matroska/MP4 header), so it takes about a second and downloads
// nothing. The NFO and subtitle files that came with the upload sit next to
// the video on the mount and are read too. The result is stored for that
// exact indexer upload and shown on its stream card from then on.

const (
	// MeasuredMediaVersion is stored with each measurement.
	MeasuredMediaVersion = 1
	// remeasureAfter is how long a measurement is trusted before the same
	// upload is read again when it is prepared once more.
	remeasureAfter = 60 * 24 * time.Hour
	// unreadableRetryAfter keeps an unreadable upload from being read on
	// every preparation.
	unreadableRetryAfter = 24 * time.Hour
	measureTimeout       = 90 * time.Second
	maxConcurrentMeasure = 4
	maxNFOBytes          = 256 << 10
	maxSiblingFiles      = 400
)

// MeasuredMedia is the stored description of one prepared upload.
type MeasuredMedia struct {
	// Only information known before preparing this upload is used to
	// learn from subsequent track measurements.
	Selection       *StreamSelection `json:"selection,omitempty"`
	Version         int              `json:"version"`
	File            string           `json:"file"`
	DurationSeconds float64          `json:"duration_seconds,omitempty"`
	Width           int              `json:"width,omitempty"`
	Height          int              `json:"height,omitempty"`
	VideoCodec      string           `json:"video_codec,omitempty"`
	// DynamicRange is "pq" (HDR10 family) or "hlg"; Dolby Vision is not
	// visible in the fields read, so the release name still decides that.
	DynamicRange string `json:"dynamic_range,omitempty"`
	// DVProfile and DVCompatibility describe a Dolby Vision video track;
	// compatibility 0 (profile 5) has no HDR10 fallback.
	DVProfile       int                `json:"dv_profile,omitempty"`
	DVCompatibility *int               `json:"dv_compatibility,omitempty"`
	Audio           []MeasuredAudio    `json:"audio"`
	Subtitles       []MeasuredSubtitle `json:"subtitles"`
	// NFO languages come from the NFO file shipped inside the upload.
	NFOAudio     []string `json:"nfo_audio,omitempty"`
	NFOSubtitles []string `json:"nfo_subtitles,omitempty"`
	HasNFO       bool     `json:"has_nfo,omitempty"`
}

// MeasuredAudio is one audio track.
type MeasuredAudio struct {
	// Language is a two-letter code, or empty when the track does not say.
	Language string `json:"language,omitempty"`
	Codec    string `json:"codec,omitempty"`
	Channels int    `json:"channels,omitempty"`
	Title    string `json:"title,omitempty"`
	Default  bool   `json:"default,omitempty"`
	// Extra marks commentary and audio description: not the programme's
	// spoken language.
	Extra bool `json:"extra,omitempty"`
}

// MeasuredSubtitle is one subtitle track or subtitle file.
type MeasuredSubtitle struct {
	Language        string `json:"language,omitempty"`
	Forced          bool   `json:"forced,omitempty"`
	HearingImpaired bool   `json:"hearing_impaired,omitempty"`
	External        bool   `json:"external,omitempty"`
	Title           string `json:"title,omitempty"`
}

type streamMeasureState struct {
	mu     sync.Mutex
	active int
	// running holds uploads being measured, so two preparations of the same
	// upload read it once.
	running map[postgres.StreamMeasurementKey]bool
}

// measureAfterPrepare starts a background measurement of a prepared upload.
// It never delays or fails the preparation itself.
func (p *StreamPreparer) measureAfterPrepare(key postgres.StreamMeasurementKey, choice browseChoice, nzb []byte, prepared PreparedStream) {
	if p.MediaProbe == nil || p.Browse == nil || p.Browse.Search == nil || p.Browse.Search.Store == nil {
		return
	}
	p.measure.mu.Lock()
	if p.measure.running == nil {
		p.measure.running = map[postgres.StreamMeasurementKey]bool{}
	}
	if p.measure.running[key] || p.measure.active >= maxConcurrentMeasure {
		p.measure.mu.Unlock()
		return
	}
	p.measure.running[key] = true
	p.measure.active++
	p.measure.mu.Unlock()
	hash := sha256.Sum256(nzb)
	go func() {
		defer func() {
			p.measure.mu.Lock()
			delete(p.measure.running, key)
			p.measure.active--
			p.measure.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), measureTimeout)
		defer cancel()
		_ = p.measureUpload(ctx, key, choice, hash, prepared.Path)
	}()
}

func (p *StreamPreparer) measureUpload(ctx context.Context, key postgres.StreamMeasurementKey, choice browseChoice, hash [32]byte, preparedPath string) error {
	store := p.Browse.Search.Store
	existing, err := store.StreamMeasurements(ctx, []postgres.StreamMeasurementKey{key})
	if err != nil {
		return err
	}
	if previous, found := existing[key]; found && previous.NZBSHA256 == hash {
		age := time.Since(previous.MeasuredAt)
		var old MeasuredMedia
		sameFile := json.Unmarshal(previous.Media, &old) == nil && old.Version == MeasuredMediaVersion && old.File == preparedPath
		if previous.Outcome == "measured" && sameFile && age < remeasureAfter || previous.Outcome == "unreadable" && age < unreadableRetryAfter {
			return nil
		}
	}
	if key.Part != "" {
		// Owner rule (upload rules): one measured episode of a season pack
		// gives the languages of every episode in it; the rest are not read.
		uploads, err := store.StreamUploadMeasurements(ctx, []postgres.StreamMeasurementKey{key})
		if err != nil {
			return err
		}
		if other, found := uploads[key]; found && other.Part != key.Part && other.NZBSHA256 == hash && time.Since(other.MeasuredAt) < remeasureAfter {
			return nil
		}
	}
	integrations, err := store.ListIntegrations(ctx)
	if err != nil {
		return err
	}
	root := defaultAltMountRoot(integrations)
	relative := strings.TrimPrefix(preparedPath, "/")
	if clean, err := library.ValidateRelative(relative); root == "" || err != nil || clean != relative {
		return errors.New("prepared file is not on a known mount")
	}
	measurement := postgres.StreamMeasurement{IntegrationID: key.IntegrationID, NativeGUID: key.NativeGUID, Part: key.Part, Title: choice.observation.Title, NZBSHA256: hash, MeasuredAt: time.Now().UTC()}
	evidence, err := p.inspectPrepared(ctx, root, relative)
	if err != nil && !definitiveMediaError(err) {
		// A slow or briefly missing mount file says nothing about the
		// upload; it is read again the next time it is prepared.
		return err
	}
	media := MeasuredMedia{Version: MeasuredMediaVersion, File: "/" + relative, Audio: []MeasuredAudio{}, Subtitles: []MeasuredSubtitle{}}
	if err != nil {
		if previous, found := existing[key]; found && previous.Outcome == "measured" && previous.NZBSHA256 == hash {
			// One failed read never replaces a good measurement of the
			// same NZB.
			return err
		}
		measurement.Outcome = "unreadable"
	} else {
		measurement.Outcome = "measured"
		media = measuredFromEvidence(evidence, "/"+relative)
		siblings := readSiblings(ctx, root, relative)
		media.Subtitles = append(media.Subtitles, siblings.subtitles...)
		if siblings.nfo != nil {
			media.HasNFO = true
			nfo := newznab.ParseNFOLanguages(siblings.nfo)
			if nfo.AudioKnown {
				media.NFOAudio = twoLetterCodes(nfo.Audio)
			}
			if nfo.SubtitlesKnown {
				media.NFOSubtitles = twoLetterCodes(nfo.Subtitles)
			}
		}
		measurement.FileSize = siblings.videoSize
	}
	media.Selection = &StreamSelection{ID: choice.input.identityKey(), Year: int(choice.input.Year), Season: int(choice.input.Season), Audio: observedAudio(choice.observation.Facts)}
	raw, err := json.Marshal(media)
	if err != nil {
		return err
	}
	measurement.Media = raw
	return store.SaveStreamMeasurement(ctx, measurement)
}
