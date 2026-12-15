package stremio

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A viewer over their concurrent stream limit gets a short Danish message
// video instead of the film they asked for. It is generated once per text
// (the count of active screens only changes a few times) and cached in memory.

//go:embed assets/Fredoka.ttf
var messageVideoFont []byte

const (
	playbackKindMessage    = "message"
	concurrentLimitFailure = "concurrent_stream_limit"
	playbackMessageSeconds = 3
	messageVideoMaxBytes   = 4 << 20
	messageVideoTimeout    = 30 * time.Second
	messageVideoCacheMax   = 16
)

var messageVideoModTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type messageVideoFactory func(context.Context, string) ([]byte, error)

// messageVideo returns the cached video for text, generating it on first use.
func (tracker *playbackTracker) messageVideo(ctx context.Context, text string) ([]byte, error) {
	tracker.videoMu.Lock()
	if raw, ok := tracker.videos[text]; ok {
		tracker.videoMu.Unlock()
		return raw, nil
	}
	factory := tracker.messageVideoFn
	tracker.videoMu.Unlock()
	if factory == nil {
		factory = generateMessageVideo
	}
	raw, err := factory(ctx, text)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > messageVideoMaxBytes {
		return nil, fmt.Errorf("message video has %d bytes", len(raw))
	}
	tracker.videoMu.Lock()
	if tracker.videos == nil {
		tracker.videos = map[string][]byte{}
	}
	if len(tracker.videos) >= messageVideoCacheMax {
		clear(tracker.videos)
	}
	tracker.videos[text] = raw
	tracker.videoMu.Unlock()
	return raw, nil
}

// serveMessageVideo answers a media request with the short message video and
// registers it as a live playback entry so the owner sees it on Afspilning.
// It returns false when no message video can be made, so the caller can
// answer with a plain error instead.
func serveMessageVideo(w http.ResponseWriter, r *http.Request, tracker *playbackTracker, key string, viewer requestViewer, message string) bool {
	if tracker == nil {
		return false
	}
	video, err := tracker.messageVideo(r.Context(), message)
	if err != nil {
		logf("message video: %v", err)
		return false
	}
	sessionKey := "message|" + key
	streamCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	control := http.NewResponseController(w)
	stop := func() {
		cancel()
		_ = control.SetWriteDeadline(time.Now())
	}
	report := tracker.admitMessage(sessionKey, viewer, message, r, int64(len(video)), stop)
	if report == nil {
		http.Error(w, message, http.StatusGone)
		return true
	}
	counter := &countingWriter{
		ResponseWriter: w, startedAt: time.Now(), ctx: streamCtx,
		onTotal: func(total int64) { tracker.noteFileSize(sessionKey, total) },
		report:  report,
	}
	defer func() { report(counter.sent, true) }()
	header := w.Header()
	header.Set("Content-Type", "video/mp4")
	header.Set("Cache-Control", "private, no-store")
	header.Set("Accept-Ranges", "bytes")
	http.ServeContent(counter, r.WithContext(streamCtx), "besked.mp4", messageVideoModTime, bytes.NewReader(video))
	return true
}

// streamLimitCard answers a stream list while the viewer is over their limit:
// one stream entry with the Danish message and a URL to the short video,
// instead of the film's sources.
func (a *addon) streamLimitCard(r *http.Request, t target) (map[string]any, bool) {
	if a.playback == nil {
		return nil, false
	}
	viewer := viewerFrom(r.Context())
	info := playbackInfo{Kind: t.Kind, Title: t.IMDb, IMDb: t.IMDb, Season: t.Season, Episode: t.Episode}
	message, blocked := a.playback.limitMessageFor(viewer, info, clientAddress(r))
	if !blocked {
		return nil, false
	}
	a.playback.recordLimitRefusal(viewer)
	return map[string]any{
		"name":          "Media Manager",
		"title":         message,
		"url":           a.baseURL() + "/besked",
		"behaviorHints": map[string]any{"notWebReady": false},
	}, true
}

// messageVideo serves the short Danish message video for a viewer over their
// concurrent stream limit, and records it as a live entry for Afspilning.
func (a *addon) messageVideo(w http.ResponseWriter, r *http.Request) {
	tracker := a.playback
	if tracker == nil {
		http.NotFound(w, r)
		return
	}
	viewer := viewerFrom(r.Context())
	message := tracker.viewerLimitMessage(viewer)
	key := playbackRequestKey(viewer, "besked", r)
	if !serveMessageVideo(w, r, tracker, key, viewer, message) {
		http.Error(w, message, http.StatusServiceUnavailable)
	}
}

func ffmpegFilterPath(path string) string {
	return strings.NewReplacer(
		`\`, `\\`,
		`:`, `\:`,
		`,`, `\,`,
		`'`, `\'`,
		`[`, `\[`,
		`]`, `\]`,
		`;`, `\;`,
	).Replace(path)
}

// generateMessageVideo draws message on a calm dark background with ffmpeg
// and returns an MP4 that Stremio, Nuvio and browsers all play.
func generateMessageVideo(ctx context.Context, message string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "media-manager-besked-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	fontPath := filepath.Join(dir, "font.ttf")
	textPath := filepath.Join(dir, "besked.txt")
	outputPath := filepath.Join(dir, "besked.mp4")
	if err := os.WriteFile(fontPath, messageVideoFont, 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(textPath, []byte(message), 0o600); err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(ctx, messageVideoTimeout)
	defer cancel()
	filter := fmt.Sprintf(
		"drawtext=fontfile=%s:textfile=%s:expansion=none:fontcolor=0xf0f7f3:fontsize=56:x=(w-text_w)/2:y=(h-text_h)/2",
		ffmpegFilterPath(fontPath), ffmpegFilterPath(textPath),
	)
	args := []string{
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x0b1410:s=1280x720:r=10:d=%d", playbackMessageSeconds),
		"-vf", filter,
		"-an", "-c:v", "libx264", "-preset", "veryfast", "-crf", "30",
		"-profile:v", "baseline", "-level", "3.1", "-pix_fmt", "yuv420p",
		"-movflags", "+faststart", outputPath,
	}
	cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		return nil, err
	}
	if info.Size() <= 0 || info.Size() > messageVideoMaxBytes {
		return nil, fmt.Errorf("message video has %d bytes", info.Size())
	}
	return os.ReadFile(outputPath)
}
