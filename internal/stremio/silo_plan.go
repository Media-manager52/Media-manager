package stremio

import (
	"strconv"
	"strings"
)

func siloPlanMimeType(container string) string {
	switch strings.ToLower(container) {
	case "mp4", "m4v":
		return "video/mp4"
	case "mov":
		return "video/quicktime"
	case "mkv", "matroska":
		return "video/x-matroska"
	case "webm":
		return "video/webm"
	case "avi":
		return "video/x-msvideo"
	case "ts", "m2ts", "mpegts":
		return "video/mp2t"
	}
	return "application/octet-stream"
}

func siloSubtitleCodecsForContainer(container string) []string {
	switch strings.ToLower(container) {
	case "mkv", "matroska":
		return []string{"subrip", "ass", "ssa", "webvtt", "hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle"}
	case "webm":
		return []string{"webvtt"}
	case "ts", "m2ts", "mpegts":
		return []string{"hdmv_pgs_subtitle"}
	case "mp4", "mov", "m4v":
		return []string{"mov_text"}
	}
	return []string{"subrip", "ass", "ssa", "webvtt"}
}

func siloSubtitleSupported(container, codec string) bool {
	codec = strings.ToLower(strings.TrimSpace(codec))
	if codec == "subrip" {
		// ffprobe spells SubRip either way in newer builds.
		if strings.EqualFold(container, "mkv") || strings.EqualFold(container, "matroska") {
			return true
		}
	}
	for _, allowed := range siloSubtitleCodecsForContainer(container) {
		if allowed == codec {
			return true
		}
	}
	return false
}

func (s *siloServer) buildDecision(session *siloSession) map[string]any {
	plan := s.buildPlan(session)
	return map[string]any{
		"protocol_version": 3,
		"server_features":  siloPlanFeatures,
		"outcome":          "playable",
		"session_id":       session.ID,
		"playback_plan":    plan,
	}
}

func (s *siloServer) buildPlan(session *siloSession) map[string]any {
	view := session.View
	fileID := view.NumericID
	if versionFile := view.File; versionFile.ID != "" {
		// Keep the registered number stable for this file.
		if ref, ok := s.lookupFile(fileID); !ok || ref.FileID != versionFile.ID {
			fileID = s.registerFile(versionFile, session.FileRef.Kind, session.FileRef.Season, session.FileRef.Episode, session.FileRef.IMDb)
		}
	}
	subtitleInventory := []any{}
	selectedSubtitleRow := map[string]any{}
	embeddedSubtitle := map[string]any{}
	subtitleMode := "off"
	subtitleTrackID := ""
	if session.HasSubtitle && session.SubtitlePlace >= 0 && session.SubtitlePlace < len(view.Probe.Subtitle) {
		sub := view.Probe.Subtitle[session.SubtitlePlace]
		if siloSubtitleSupported(view.Container, sub.Codec) {
			subtitleMode = "render"
			subtitleTrackID = siloTrackID(fileID, "subtitle", session.SubtitlePlace)
			embeddedSubtitle = map[string]any{"stream_index": sub.Index}
		}
	}
	for i, sub := range view.Probe.Subtitle {
		trackID := siloTrackID(fileID, "subtitle", i)
		supported := siloSubtitleSupported(view.Container, sub.Codec)
		row := map[string]any{
			"track_id": trackID, "combined_index": i, "source": "embedded",
			"codec": sub.Codec, "language": normalizeLanguageTag(sub.Language), "label": sub.Title,
			"forced": sub.Forced, "default": sub.Default, "hearing_impaired": sub.HearingImpaired,
			"delivery": "embedded", "stream_index": sub.Index, "native_selectable": supported,
		}
		if !supported {
			row["delivery"] = "burn_in_only"
			row["unplayable"] = true
		}
		subtitleInventory = append(subtitleInventory, row)
		if subtitleMode == "render" && i == session.SubtitlePlace {
			selectedSubtitleRow = row
		}
	}
	subtitleDecision := map[string]any{"mode": subtitleMode, "inventory": subtitleInventory}
	if subtitleMode == "render" {
		subtitleDecision["track_id"] = subtitleTrackID
		subtitleDecision["embedded"] = embeddedSubtitle
	}
	selectedTracks := map[string]any{}
	if len(view.AudioTracks) > 0 {
		audioPlace := session.AudioPlace
		if audioPlace < 0 || audioPlace >= len(view.AudioTracks) {
			audioPlace = 0
		}
		selectedTracks["audio"] = map[string]any{
			"id": siloTrackID(fileID, "audio", audioPlace), "index": audioPlace,
		}
	}
	if subtitleMode == "render" && len(selectedSubtitleRow) > 0 {
		selectedTracks["subtitle"] = map[string]any{
			"id": subtitleTrackID, "index": session.SubtitlePlace,
		}
	}
	videoCodec := view.VideoCodec
	var width, height, frameRate float64
	var channels int
	var layout string
	if len(view.Probe.Video) > 0 {
		width = float64(view.Probe.Video[0].Width)
		height = float64(view.Probe.Video[0].Height)
		frameRate = parseFrameRate(view.Probe.Video[0].FrameRate)
	}
	audioIndex := 0
	if session.AudioPlace >= 0 && session.AudioPlace < len(view.Probe.Audio) {
		audioIndex = session.AudioPlace
	}
	if len(view.Probe.Audio) > audioIndex {
		channels = view.Probe.Audio[audioIndex].Channels
		layout = view.Probe.Audio[audioIndex].ChannelLayout
	}
	dynamicRange := "sdr"
	dolbyVision := false
	hdr10 := false
	hlg := false
	hdr10Plus := false
	if len(view.Probe.Video) > 0 {
		v := view.Probe.Video[0]
		if v.DVProfile > 0 {
			dolbyVision = true
			dynamicRange = "dolby_vision"
		} else {
			switch strings.ToLower(v.ColorTransfer) {
			case "smpte2084":
				hdr10 = true
				dynamicRange = "hdr10"
			case "arib-std-b67":
				hlg = true
				dynamicRange = "hlg"
			}
		}
	} else if view.HDR {
		hdr10 = true
		dynamicRange = "hdr10"
	}
	bitrateKbps := view.Bitrate
	source := map[string]any{
		"media_file_id": fileID, "container": view.Container, "video_codec": videoCodec,
		"audio_codec": view.AudioCodec, "width": int(width), "height": int(height),
		"bitrate_kbps": bitrateKbps, "duration_seconds": view.Duration,
		"dynamic_range": dynamicRange, "dv_enhancement_layer": "none", "hdr10_plus": hdr10Plus,
	}
	if channels > 0 {
		source["audio_channels"] = channels
	}
	if layout != "" {
		source["audio_layout"] = layout
	}
	if frameRate > 0 {
		source["frame_rate"] = frameRate
	}
	recipe := map[string]any{
		"video_codec": videoCodec, "audio_codec": view.AudioCodec,
		"width": int(width), "height": int(height), "bitrate_kbps": bitrateKbps,
		"audio_channels": channels, "audio_layout": layout, "dynamic_range": dynamicRange,
	}
	if frameRate > 0 {
		recipe["frame_rate"] = frameRate
	}
	claims := map[string]any{
		"video": map[string]any{
			"dolby_vision": dolbyVision, "hdr10": hdr10, "hdr10_plus": hdr10Plus, "hlg": hlg,
		},
		"audio": map[string]any{"passthrough": false, "atmos_preserved": false, "codec": view.AudioCodec},
		"subtitles": map[string]any{
			"ass_styling_preserved": true, "bitmap_overlay": true, "bitmap_sidecar": false,
		},
	}
	requestedFileID := fileID
	if session.RequestedID != "" {
		requestedFileID = session.RequestedID
	}
	plan := map[string]any{
		"protocol_version": 3,
		"plan_id":          siloRandomID("plan-"),
		"plan_attempt_key": siloRandomID("attempt-"),
		"session_id":       session.ID,
		"delivery":         "original_http",
		"stream": map[string]any{
			"url": "/api/v2/stream/" + session.ID, "protocol": "http_progressive",
			"container": view.Container, "mime_type": siloPlanMimeType(view.Container),
			"headers": map[string]string{}, "header_refresh": "none",
		},
		"timeline": map[string]any{
			"source_start_seconds": 0.0, "stream_origin_seconds": 0.0,
			"player_start_seconds": session.Position, "timeline_offset_seconds": 0.0,
			"can_seek_anywhere": true, "seek_restoration": "player_position",
		},
		"selected_tracks":          selectedTracks,
		"effective_recipe":         recipe,
		"claims":                   claims,
		"subtitle":                 subtitleDecision,
		"transformations":          []any{},
		"applied_quirks":           []any{},
		"runtime_corrections":      []string{},
		"available_qualities":      []any{},
		"degradation_warnings":     []any{},
		"decision_reason":          "direct_play",
		"requested_media_file_id":  requestedFileID,
		"effective_media_file_id":  fileID,
		"source":                   source,
		"subtitle_fidelity_policy": "compatible",
		"media_transport":          "regular",
	}
	// Track the active plan identity so reports and replans can refer to it.
	session.PlanID = plan["plan_id"].(string)
	session.PlanAttemptKey = plan["plan_attempt_key"].(string)
	return plan
}

func parseFrameRate(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0/0" {
		return 0
	}
	if num, den, ok := strings.Cut(raw, "/"); ok {
		n, errNum := strconv.ParseFloat(num, 64)
		d, errDen := strconv.ParseFloat(den, 64)
		if errNum == nil && errDen == nil && d > 0 {
			return n / d
		}
	}
	if v, err := strconv.ParseFloat(raw, 64); err == nil {
		return v
	}
	return 0
}
