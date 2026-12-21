package stremio

import (
	"context"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func firstOrEmpty(values []string) string {
	if len(values) > 0 {
		return values[0]
	}
	return ""
}

func normalizeSiloContainer(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return ""
	}
	first := strings.Split(name, ",")[0]
	switch first {
	case "matroska":
		return "mkv"
	case "mov", "mp4", "m4a", "3gp", "3g2", "mj2":
		return "mp4"
	case "mpegts":
		return "ts"
	}
	return first
}

func normalizeCodecName(codec string) string {
	codec = strings.ToLower(strings.TrimSpace(codec))
	switch codec {
	case "avc1", "avc", "h.264":
		return "h264"
	case "hvc1", "hev1", "hevc", "h.265":
		return "hevc"
	case "eac3", "ec-3", "e-ac-3":
		return "eac3"
	case "ac-3":
		return "ac3"
	case "dca", "dts-hd", "dtshd", "dts":
		return "dts"
	case "mlp":
		return "truehd"
	}
	return codec
}

func normalizeResolutionLabel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.Contains(value, "2160") || strings.Contains(value, "4k") || strings.Contains(value, "uhd"):
		return "4K"
	case strings.Contains(value, "1080"):
		return "1080p"
	case strings.Contains(value, "720"):
		return "720p"
	case strings.Contains(value, "576"):
		return "576p"
	case strings.Contains(value, "480"):
		return "480p"
	}
	return ""
}

func resolutionLabelFromSize(width, height int) string {
	w, h := width, height
	switch {
	case w >= 3200 || h >= 2000:
		return "4K"
	case w >= 1800 || h >= 1000:
		return "1080p"
	case w >= 1200 || h >= 700:
		return "720p"
	case h > 0:
		return strconv.Itoa(h) + "p"
	}
	return ""
}

func isHDRVideo(track siloProbeTrack) bool {
	if track.DVProfile > 0 {
		return true
	}
	switch strings.ToLower(track.ColorTransfer) {
	case "smpte2084", "arib-std-b67", "smpte-st-2084":
		return true
	}
	return false
}

func siloWaitPreparedSize(ctx context.Context, a *addon, relative string) int64 {
	handle, _, err := openContainedWhenVisible(ctx, a.cfg.AltMountRoot, relative, preparedVisibleWait)
	if err != nil {
		return 0
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

// serveSiloFile streams a verified file from the read-only AltMount mount with
// Range support, so the Silo player can seek.
func (s *siloServer) serveSiloFile(w http.ResponseWriter, r *http.Request, a *addon, relative string) bool {
	handle, full, err := openContainedWhenVisible(r.Context(), a.cfg.AltMountRoot, relative, 2*time.Second)
	if err != nil {
		return false
	}
	defer handle.Close()
	info, err := handle.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	ext := strings.ToLower(filepath.Ext(full))
	contentType := videoTypes[ext]
	if contentType == "" {
		contentType = mime.TypeByExtension(ext)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-transform")
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, "", info.ModTime(), handle)
	return true
}
