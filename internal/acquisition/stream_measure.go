package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/languages"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/mediainfo"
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
	Version         int     `json:"version"`
	File            string  `json:"file"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Width           int     `json:"width,omitempty"`
	Height          int     `json:"height,omitempty"`
	VideoCodec      string  `json:"video_codec,omitempty"`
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
func (p *StreamPreparer) measureAfterPrepare(key postgres.StreamMeasurementKey, title string, nzb []byte, prepared PreparedStream) {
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
		_ = p.measureUpload(ctx, key, title, hash, prepared.Path)
	}()
}

func (p *StreamPreparer) measureUpload(ctx context.Context, key postgres.StreamMeasurementKey, title string, hash [32]byte, preparedPath string) error {
	store := p.Browse.Search.Store
	existing, err := store.StreamMeasurements(ctx, []postgres.StreamMeasurementKey{key})
	if err != nil {
		return err
	}
	if previous, found := existing[key]; found && previous.NZBSHA256 == hash {
		age := time.Since(previous.MeasuredAt)
		if previous.Outcome == "measured" && age < remeasureAfter || previous.Outcome == "unreadable" && age < unreadableRetryAfter {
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
		if other, found := uploads[postgres.StreamMeasurementKey{IntegrationID: key.IntegrationID, NativeGUID: key.NativeGUID}]; found && other.NZBSHA256 == hash && time.Since(other.MeasuredAt) < remeasureAfter {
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
	measurement := postgres.StreamMeasurement{IntegrationID: key.IntegrationID, NativeGUID: key.NativeGUID, Part: key.Part, Title: title, NZBSHA256: hash, MeasuredAt: time.Now().UTC()}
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
	raw, err := json.Marshal(media)
	if err != nil {
		return err
	}
	measurement.Media = raw
	return store.SaveStreamMeasurement(ctx, measurement)
}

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

var (
	// Commentary and audio description are extra tracks, never the
	// programme's spoken language.
	// "Director's Cut" names an edition, so directors only count together
	// with "comment"/"kommentar".
	extraAudioTitle = regexp.MustCompile(`(?i)comment|kommentar|descri|beskriv|synstolk|syntolk|tolkning|narrat|isolated|music only|score only|m&e|(?:^|[^a-z])(?:ad|dvs)(?:[^a-z]|$)`)
	forcedTitle     = regexp.MustCompile(`(?i)forced|tvungen|tvunget|tvungne|forcé|erzwungen|fremmedsprog|partial|(?:^|[^a-z])(?:foreign|signs|songs)(?:[^a-z]|$)`)
	hearingTitle    = regexp.MustCompile(`(?i)sdh|hearing|hørehæm|(?:^|[^a-z])(?:cc|hi)(?:[^a-z]|$)`)
	titleWord       = regexp.MustCompile(`[\p{L}]+`)
)

// trackLanguage is the track's language tag when it names a real language,
// else the first language named in its title ("Dansk", "English (SDH)").
// "und" (undetermined) and unknown codes give "".
//
// A title naming another language wins over "eng": Matroska reports a track
// without a language element as English, so a Danish dub muxed without one
// says "eng" while its title says "Dansk".
func trackLanguage(track mediainfo.Track) string {
	tagged := twoLetter(track.Language)
	if tagged != "" && tagged != "en" {
		return tagged
	}
	for _, word := range titleWord.FindAllString(track.Title, 4) {
		if code := twoLetter(word); code != "" && (len(word) > 3 || strings.EqualFold(word, "dk")) {
			return code
		}
	}
	return tagged
}

// twoLetter accepts only languages the language table knows: ISO 639-1
// codes, the common three-letter codes and English or native names.
func twoLetter(value string) string {
	code, ok := languages.Canonical(value)
	if !ok || !knownLanguages[code] {
		return ""
	}
	return code
}

// knownLanguages are the ISO 639-1 codes media tracks and subtitle files
// use. Other two-letter tokens in file names (hd, sd, us, cc) are not
// languages.
var knownLanguages = func() map[string]bool {
	known := map[string]bool{}
	for _, code := range strings.Fields(`af ar az be bg bn bs ca cs cy da de el en es et eu fa fi fil fo fr ga gl gu he hi hr hu hy id is it ja ka kk km kn ko ku lo lt lv mk ml mn mr ms my nb ne nl nn no pa pl ps pt ro ru si sk sl so sq sr sv sw ta te th tl tr uk ur uz vi zh zu`) {
		known[code] = true
	}
	return known
}()

func twoLetterCodes(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		if code := twoLetter(value); code != "" && !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}

type siblingFiles struct {
	subtitles []MeasuredSubtitle
	nfo       []byte
	videoSize int64
}

var subtitleExtensions = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true}

// readSiblings reads the folder of the prepared video: its size, subtitle
// files named after it (Video.da.srt, Video.Forced.da.srt) and the upload's
// NFO. A season pack folder holds every episode, so only subtitle files of
// this video count. A FUSE call that hangs is left behind after the deadline.
func readSiblings(ctx context.Context, rootPath, relative string) siblingFiles {
	result := make(chan siblingFiles, 1)
	go func() {
		var found siblingFiles
		defer func() { result <- found }()
		root, err := os.OpenRoot(rootPath)
		if err != nil {
			return
		}
		defer root.Close()
		if info, err := root.Stat(relative); err == nil {
			found.videoSize = info.Size()
		}
		dir := path.Dir(relative)
		folder, err := root.Open(dir)
		if err != nil {
			return
		}
		entries, err := folder.ReadDir(maxSiblingFiles)
		folder.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return
		}
		stem := strings.ToLower(strings.TrimSuffix(path.Base(relative), path.Ext(relative)))
		var nfos []string
		ownNFO := ""
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			extension := path.Ext(lower)
			base := strings.TrimSuffix(lower, extension)
			switch {
			case extension == ".nfo":
				nfos = append(nfos, name)
				if base == stem {
					ownNFO = name
				}
			case subtitleExtensions[extension] && strings.HasPrefix(base, stem) && len(base) > len(stem) && strings.ContainsRune("._- ", rune(base[len(stem)])):
				// Video.da.srt, not Video2.da.srt or Show.S01E010.da.srt.
				found.subtitles = append(found.subtitles, externalSubtitle(base[len(stem):]))
			}
		}
		// The NFO beside this video: its own (Video.nfo), else the only one
		// in a release folder. A season pack with one NFO per episode, or a
		// file straight in the category folder, gives none.
		if ownNFO == "" && len(nfos) == 1 && strings.Contains(dir, "/") {
			ownNFO = nfos[0]
		}
		if ownNFO != "" {
			found.nfo = readBounded(root, path.Join(dir, ownNFO), maxNFOBytes)
		}
	}()
	select {
	case found := <-result:
		return found
	case <-ctx.Done():
		return siblingFiles{}
	}
}

func readBounded(root *os.Root, name string, limit int64) []byte {
	file, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(body)) > limit || len(body) == 0 {
		return nil
	}
	return body
}

// externalSubtitle reads the words between a video's name and the subtitle
// extension: ".da", ".Forced.da", ".en.sdh", ".Danish".
func externalSubtitle(suffix string) MeasuredSubtitle {
	subtitle := MeasuredSubtitle{External: true}
	for _, word := range strings.FieldsFunc(strings.ToLower(suffix), func(r rune) bool { return r == '.' || r == '_' || r == ' ' || r == '-' || r == '[' || r == ']' }) {
		switch word {
		case "forced", "tvungen", "tvungne", "foreign", "signs":
			subtitle.Forced = true
			continue
		case "sdh", "cc":
			subtitle.HearingImpaired = true
			continue
		case "hi":
			// "hi" after a language is hearing-impaired; on its own it
			// is Hindi.
			if subtitle.Language != "" {
				subtitle.HearingImpaired = true
				continue
			}
		}
		if subtitle.Language == "" {
			subtitle.Language = twoLetter(word)
		}
	}
	return subtitle
}
