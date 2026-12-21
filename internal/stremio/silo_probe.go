package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// siloProbeTrack is one stream ffprobe reports for a media file.
type siloProbeTrack struct {
	Index           int
	CodecType       string
	Codec           string
	Profile         string
	Width           int
	Height          int
	Channels        int
	ChannelLayout   string
	Language        string
	Title           string
	Default         bool
	Forced          bool
	HearingImpaired bool
	ColorTransfer   string
	ColorPrimaries  string
	ColorSpace      string
	PixFmt          string
	DVProfile       int
	DVCompatibility *int
	FrameRate       string
	BitRate         int64
}

type siloMediaProbe struct {
	Duration  float64
	Container string
	Video     []siloProbeTrack
	Audio     []siloProbeTrack
	Subtitle  []siloProbeTrack
}

type siloProbeCache struct {
	probe siloMediaProbe
	err   error
	at    time.Time
}

const siloMaxFileRefs = 8192

type siloFileRef struct {
	FileID  string
	URLKind string // "play" (library file) or "usenet" (release choice)
	Kind    string // movie, episode or series
	IMDb    string
	Season  int
	Episode int
	Target  target
	SeenAt  time.Time
}

type siloFileView struct {
	NumericID    string
	File         managedFile
	Probe        siloMediaProbe
	Container    string
	Resolution   string
	VideoCodec   string
	AudioCodec   string
	HDR          bool
	Duration     int
	Bitrate      int
	Size         int64
	VideoTracks  []map[string]any
	AudioTracks  []map[string]any
	Subtitles    []map[string]any
	SubtitleJSON []map[string]any
}

// probeFile runs a bounded ffprobe over the file on the read-only AltMount
// mount. The result is cached briefly by path and size so opening a title and
// starting it do not probe the same file twice.
func (s *siloServer) probeFile(ctx context.Context, a *addon, file managedFile) (siloMediaProbe, error) {
	key := file.SourceRelative + "|" + strconv.FormatInt(file.SourceSizeBytes, 10)
	s.mu.Lock()
	cached, ok := s.probes[key]
	s.mu.Unlock()
	if ok && time.Since(cached.at) < 10*time.Minute {
		return cached.probe, cached.err
	}
	full, err := containedPath(a.cfg.AltMountRoot, file.SourceRelative)
	if err != nil {
		return siloMediaProbe{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "ffprobe", "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", full)
	output, err := cmd.Output()
	var probe siloMediaProbe
	if err != nil {
		if len(output) > 0 {
			_ = json.Unmarshal(output, &probe)
		}
	} else {
		probe, err = parseSiloProbe(output)
	}
	if err != nil && runCtx.Err() != nil {
		err = errors.New("ffprobe timed out")
	}
	if err != nil {
		// Never cache client-canceled or failed ffprobe calls globally; a
		// canceled navigation or brief FUSE delay must not poison other viewers.
		return siloMediaProbe{}, err
	}
	s.mu.Lock()
	if len(s.probes) > 2048 {
		for k := range s.probes {
			delete(s.probes, k)
		}
	}
	s.probes[key] = siloProbeCache{probe: probe, at: time.Now()}
	s.mu.Unlock()
	return probe, nil
}

func parseSiloProbe(raw []byte) (siloMediaProbe, error) {
	var doc struct {
		Format struct {
			Duration   string `json:"duration"`
			FormatName string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			Index          int            `json:"index"`
			CodecType      string         `json:"codec_type"`
			CodecName      string         `json:"codec_name"`
			Profile        string         `json:"profile"`
			Width          int            `json:"width"`
			Height         int            `json:"height"`
			Channels       int            `json:"channels"`
			ChannelLayout  string         `json:"channel_layout"`
			ColorTransfer  string         `json:"color_transfer"`
			ColorPrimaries string         `json:"color_primaries"`
			ColorSpace     string         `json:"color_space"`
			PixFmt         string         `json:"pix_fmt"`
			AvgFrameRate   string         `json:"avg_frame_rate"`
			BitRate        string         `json:"bit_rate"`
			Tags           map[string]any `json:"tags"`
			Disposition    map[string]int `json:"disposition"`
			SideDataList   []struct {
				SideDataType string `json:"side_data_type"`
			} `json:"side_data_list"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return siloMediaProbe{}, err
	}
	probe := siloMediaProbe{Container: doc.Format.FormatName}
	probe.Duration, _ = strconv.ParseFloat(doc.Format.Duration, 64)
	for _, stream := range doc.Streams {
		track := siloProbeTrack{
			Index: stream.Index, CodecType: stream.CodecType, Codec: strings.ToLower(stream.CodecName),
			Profile: stream.Profile, Width: stream.Width, Height: stream.Height,
			Channels: stream.Channels, ChannelLayout: stream.ChannelLayout,
			ColorTransfer: stream.ColorTransfer, ColorPrimaries: stream.ColorPrimaries,
			ColorSpace: stream.ColorSpace, PixFmt: stream.PixFmt, FrameRate: stream.AvgFrameRate,
			Default: stream.Disposition["default"] == 1, Forced: stream.Disposition["forced"] == 1,
			HearingImpaired: stream.Disposition["hearing_impaired"] == 1,
		}
		if track.ChannelLayout == "" && stream.Tags != nil {
			track.ChannelLayout = siloString(stream.Tags["layout"])
		}
		if stream.Tags != nil {
			track.Language = normalizeLanguageTag(siloString(stream.Tags["language"]))
			track.Title = cmpOrString(siloString(stream.Tags["title"]), siloString(stream.Tags["handler_name"]))
		}
		if n, err := strconv.ParseInt(stream.BitRate, 10, 64); err == nil {
			track.BitRate = n
		}
		if strings.Contains(strings.ToLower(stream.CodecName), "dolby") || hasDoViSideData(stream.SideDataList) {
			track.DVProfile = 8
		}
		switch stream.CodecType {
		case "video":
			probe.Video = append(probe.Video, track)
		case "audio":
			probe.Audio = append(probe.Audio, track)
		case "subtitle":
			probe.Subtitle = append(probe.Subtitle, track)
		}
	}
	if probe.Duration == 0 {
		probe.Duration = 0
	}
	return probe, nil
}

func hasDoViSideData(list []struct {
	SideDataType string `json:"side_data_type"`
}) bool {
	for _, item := range list {
		if strings.Contains(strings.ToLower(item.SideDataType), "dovi") || strings.Contains(strings.ToLower(item.SideDataType), "dolby vision") {
			return true
		}
	}
	return false
}

func normalizeLanguageTag(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	switch raw {
	case "dan":
		return "da"
	case "eng":
		return "en"
	case "swe":
		return "sv"
	case "nor", "nob", "nno":
		return "nb"
	case "deu", "ger":
		return "de"
	case "fra", "fre":
		return "fr"
	case "spa":
		return "es"
	case "isl", "ice":
		return "is"
	}
	return raw
}

func cmpOrString(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *siloServer) putFileRef(n int64, ref siloFileRef, overwriteUsenet bool) {
	if ref.SeenAt.IsZero() {
		ref.SeenAt = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !overwriteUsenet {
		if existing, ok := s.files[n]; ok && existing.URLKind == "usenet" {
			return
		}
	}
	if _, exists := s.files[n]; !exists && len(s.files) >= siloMaxFileRefs {
		var oldestKey int64
		var oldestAt time.Time
		oldestUsenet := false
		for k, existing := range s.files {
			isUsenet := existing.URLKind == "usenet"
			if oldestKey == 0 || (isUsenet && !oldestUsenet) || (isUsenet == oldestUsenet && existing.SeenAt.Before(oldestAt)) {
				oldestKey, oldestAt, oldestUsenet = k, existing.SeenAt, isUsenet
			}
		}
		if oldestKey != 0 {
			delete(s.files, oldestKey)
		}
	}
	s.files[n] = ref
}

// registerFile gives a managed file a stable positive integer ID, as Silo's
// playback plan and file versions require, and remembers the reverse mapping
// for playback/start.
func (s *siloServer) registerFile(file managedFile, kind string, season, episode int, imdb string) string {
	n := hashFileID(file.ID)
	refKind := kind
	if refKind == "series" && (season > 0 || episode > 0) {
		refKind = "episode"
	}
	ref := siloFileRef{FileID: file.ID, URLKind: "play", Kind: refKind, IMDb: imdb, Season: season, Episode: episode, SeenAt: time.Now()}
	s.putFileRef(n, ref, false)
	return strconv.FormatInt(n, 10)
}

func hashFileID(id string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("media-manager-silo-file|" + id))
	n := int64(h.Sum64() & ((1 << 53) - 1))
	if n <= 0 {
		n = 1
	}
	return n
}

func (s *siloServer) lookupFile(id string) (siloFileRef, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil || n <= 0 {
		return siloFileRef{}, false
	}
	s.mu.Lock()
	ref, ok := s.files[n]
	s.mu.Unlock()
	return ref, ok
}

// fileViews turns the files Media Manager reports for a movie or episode into
// Silo versions with probed container, codec, duration, size and tracks.
func (s *siloServer) fileViews(ctx context.Context, a *addon, v Viewer, kind, imdb string, season, episode int) ([]siloFileView, error) {
	resolved, allowed := s.siloTitleAllowed(ctx, a, v, kind, imdb)
	if !allowed {
		return nil, nil
	}
	t := target{Kind: kind, IMDb: resolved}
	if kind == "series" {
		t.Season, t.Episode = season, episode
	}
	status, err := a.status(ctx, t)
	if err != nil {
		return nil, err
	}
	views := make([]siloFileView, 0, len(status.Files))
	for _, file := range status.Files {
		view := s.fileView(ctx, a, file, kind, resolved, season, episode)
		views = append(views, view)
	}
	return views, nil
}

func (s *siloServer) fileView(ctx context.Context, a *addon, file managedFile, kind, imdb string, season, episode int) siloFileView {
	probe, _ := s.probeFile(ctx, a, file)
	view := siloFileView{
		NumericID: s.registerFile(file, kind, season, episode, imdb),
		File:      file,
		Probe:     probe,
		Size:      file.SourceSizeBytes,
	}
	facts := qualityFacts{}
	if file.QualityEvidence != nil {
		facts = file.QualityEvidence.Facts
	}
	name := file.DestinationRelative
	if name == "" {
		name = file.SourceRelative
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	if ext == "" {
		ext = strings.TrimPrefix(strings.ToLower(path.Ext(file.SourceRelative)), ".")
	}
	view.Container = cmpOrString(ext, cmpOrString(facts.Container, normalizeSiloContainer(probe.Container)))
	if view.Container == "" {
		view.Container = "mkv"
	}
	if len(probe.Video) > 0 {
		v := probe.Video[0]
		view.VideoCodec = normalizeCodecName(v.Codec)
		view.Resolution = resolutionLabelFromSize(v.Width, v.Height)
		view.HDR = isHDRVideo(v)
		view.VideoTracks = append(view.VideoTracks, map[string]any{
			"codec": v.Codec, "profile": v.Profile, "width": v.Width, "height": v.Height,
			"dv_config_present": v.DVProfile > 0, "dv_bl_compat_id_present": v.DVCompatibility != nil,
			"dv_profile": v.DVProfile, "dv_bl_present": false, "dv_el_present": false, "dv_rpu_present": v.DVProfile > 0,
			"color_transfer": v.ColorTransfer, "color_primaries": v.ColorPrimaries, "color_space": v.ColorSpace,
			"pix_fmt": v.PixFmt, "interlaced": false, "frame_rate": v.FrameRate,
		})
	} else {
		view.VideoCodec = normalizeCodecName(facts.VideoCodec)
		view.Resolution = normalizeResolutionLabel(facts.Resolution)
		view.HDR = hdrTag.MatchString(name) || dolbyVisionTag.MatchString(name)
	}
	if view.Resolution == "" {
		view.Resolution = "1080p"
	}
	if view.VideoCodec == "" {
		view.VideoCodec = "h264"
	}
	if len(probe.Audio) > 0 {
		for i, audio := range probe.Audio {
			view.AudioTracks = append(view.AudioTracks, map[string]any{
				"codec": audio.Codec, "language": audio.Language, "channels": audio.Channels,
				"layout": audio.ChannelLayout, "title": audio.Title, "default": audio.Default || i == 0,
				"embedded_title": audio.Title, "bitrate": int(audio.BitRate / 1000),
			})
		}
		chosen := 0
		for i, audio := range probe.Audio {
			if audio.Default {
				chosen = i
				break
			}
		}
		view.AudioCodec = normalizeCodecName(probe.Audio[chosen].Codec)
		view.AudioTracks[chosen]["default"] = true
	} else {
		view.AudioCodec = normalizeCodecName(firstOrEmpty(facts.AudioCodecs))
		view.AudioTracks = append(view.AudioTracks, map[string]any{"codec": view.AudioCodec, "default": true})
	}
	if view.AudioCodec == "" {
		view.AudioCodec = "aac"
	}
	if len(probe.Subtitle) > 0 {
		for i, sub := range probe.Subtitle {
			row := map[string]any{
				"source": "embedded", "language": sub.Language, "forced": sub.Forced,
				"hearing_impaired": sub.HearingImpaired, "codec": sub.Codec, "title": sub.Title,
			}
			view.Subtitles = append(view.Subtitles, row)
			view.SubtitleJSON = append(view.SubtitleJSON, map[string]any{
				"codec": sub.Codec, "forced": sub.Forced, "default": sub.Default || i == 0,
				"hearing_impaired": sub.HearingImpaired, "external": false, "index": sub.Index,
				"language": sub.Language, "title": sub.Title, "embedded_title": sub.Title,
			})
		}
	} else {
		for _, language := range facts.SubtitleLanguages {
			view.Subtitles = append(view.Subtitles, map[string]any{
				"source": "embedded", "language": normalizeLanguageTag(language), "forced": false,
				"hearing_impaired": false, "title": language,
			})
		}
	}
	if view.Size <= 0 {
		view.Size = 0
	}
	duration := probe.Duration
	if duration <= 0 {
		duration = 0
	}
	view.Duration = int(duration + 0.5)
	if duration > 0 && view.Size > 0 {
		view.Bitrate = int(float64(view.Size) * 8 / duration / 1000)
	}
	return view
}
