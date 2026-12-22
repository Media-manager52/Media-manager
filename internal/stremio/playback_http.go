package stremio

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var (
	resolutionTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(2160p|4k|uhd|1080p|720p|576p|480p)(?:[.\s_-]|$)`)
	rangeStartTag = regexp.MustCompile(`^bytes=(\d+)-`)
)

// qualityLabel turns a release or file name into "4K DV", "1080p HDR", ...
func qualityLabel(name, resolution string) string {
	label := ""
	value := strings.ToLower(resolution)
	// A measured "1920x800" is a wide 1080p film: the width decides, since
	// cinema formats are letterboxed to less height.
	if width, height, ok := strings.Cut(value, "x"); ok {
		w, _ := strconv.Atoi(strings.TrimSpace(width))
		h, _ := strconv.Atoi(strings.TrimSpace(height))
		switch {
		case w >= 3200 || h >= 2000:
			label = "4K"
		case w >= 1800 || h >= 1000:
			label = "1080p"
		case w >= 1200 || h >= 700:
			label = "720p"
		case w > 0:
			label = strconv.Itoa(h) + "p"
		}
	} else {
		switch {
		case strings.Contains(value, "2160") || strings.Contains(value, "4k"):
			label = "4K"
		case strings.Contains(value, "1080"):
			label = "1080p"
		case strings.Contains(value, "720"):
			label = "720p"
		case strings.Contains(value, "576"):
			label = "576p"
		case strings.Contains(value, "480"):
			label = "480p"
		}
	}
	if label == "" {
		if match := resolutionTag.FindStringSubmatch(name); match != nil {
			switch strings.ToLower(match[1]) {
			case "2160p", "4k", "uhd":
				label = "4K"
			default:
				label = strings.ToLower(match[1])
			}
		}
	}
	switch {
	case dolbyVisionTag.MatchString(name):
		label = strings.TrimSpace(label + " DV")
	case hdrTag.MatchString(name):
		label = strings.TrimSpace(label + " HDR")
	}
	return label
}

// rangeStart is the first byte a request asks for; 0 without a Range header.
func rangeStart(r *http.Request) int64 {
	header := r.Header.Get("Range")
	if header == "" {
		return 0
	}
	if match := rangeStartTag.FindStringSubmatch(header); match != nil {
		if value, err := strconv.ParseInt(match[1], 10, 64); err == nil {
			return value
		}
	}
	return -1
}

// deviceName gives a player's user agent a short, readable name.
func deviceName(agent string) string {
	lower := strings.ToLower(agent)
	switch {
	case agent == "":
		return ""
	case strings.Contains(lower, "nuvio"):
		return "Nuvio"
	case strings.Contains(lower, "exoplayer") || strings.Contains(lower, "media3"):
		return "Android-afspiller (Nuvio/Stremio)"
	case strings.Contains(lower, "okhttp"):
		return "Nuvio / Android"
	case strings.Contains(lower, "lavf"):
		return "Nuvio / Afspiller"
	case strings.Contains(lower, "stremio"):
		return "Stremio"
	case strings.Contains(lower, "kodi"):
		return "Kodi"
	case strings.Contains(lower, "infuse"):
		return "Infuse"
	case strings.Contains(lower, "mpv") || strings.Contains(lower, "libmpv"):
		return "mpv"
	case strings.Contains(lower, "vlc"):
		return "VLC"
	case strings.Contains(lower, "iphone") || strings.Contains(lower, "ipad") || strings.Contains(lower, "appletv") || strings.Contains(lower, "applecoremedia"):
		return "Apple"
	case strings.Contains(lower, "android"):
		return "Android"
	case strings.Contains(lower, "mozilla"):
		return "Browser"
	}
	if name, _, found := strings.Cut(agent, "/"); found && len(name) <= 40 {
		return name
	}
	if len(agent) > 40 {
		return agent[:40]
	}
	return agent
}

// clientAddress is the viewer's address as the reverse proxy saw it.
func clientAddress(r *http.Request) string {
	for _, header := range []string{"X-Forwarded-For", "X-Real-Ip"} {
		if value := strings.TrimSpace(strings.Split(r.Header.Get(header), ",")[0]); value != "" {
			return value
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// parseResponseTotalSize extracts the underlying media file's total byte size
// from Content-Range (206) or Content-Length (200).
func parseResponseTotalSize(code int, header http.Header) int64 {
	switch code {
	case http.StatusPartialContent:
		if _, totalStr, ok := strings.Cut(header.Get("Content-Range"), "/"); ok {
			if total, err := strconv.ParseInt(strings.TrimSpace(totalStr), 10, 64); err == nil && total > 0 {
				return total
			}
		}
	case http.StatusOK:
		if total, err := strconv.ParseInt(strings.TrimSpace(header.Get("Content-Length")), 10, 64); err == nil && total > 0 {
			return total
		}
	}
	return 0
}

// countingWriter reports every byte of a successful video answer to the tracker.
type countingWriter struct {
	http.ResponseWriter
	ctx          context.Context
	status       int
	sent         int64
	sized        bool
	startedAt    time.Time
	firstByte    bool
	writeFailed  bool
	disconnected bool // playerClosed
	onTotal      func(total int64)
	onFirstByte  func(ttfbMs int64)
	report       func(sent int64, done bool)
	last         time.Time
}

// completed reports whether the response body announced by Content-Length was
// delivered in full, so a client closing right after a complete range is not
// mistaken for an interrupted playback.
func (writer *countingWriter) completed() bool {
	if writer.writeFailed || (writer.status != http.StatusOK && writer.status != http.StatusPartialContent) {
		return false
	}
	expected, ok := responseExpectedBytes(writer.Header(), writer.status)
	return ok && writer.sent >= expected
}

// responseExpectedBytes returns the response body length from Content-Length,
// or for a chunked 206 response from a finite single Content-Range.
func responseExpectedBytes(header http.Header, status int) (int64, bool) {
	if raw := strings.TrimSpace(header.Get("Content-Length")); raw != "" {
		length, err := strconv.ParseInt(raw, 10, 64)
		return length, err == nil && length >= 0
	}
	if status != http.StatusPartialContent {
		return 0, false
	}
	raw := strings.TrimSpace(header.Get("Content-Range"))
	span, _, found := strings.Cut(strings.TrimPrefix(raw, "bytes "), "/")
	if !found || !strings.HasPrefix(raw, "bytes ") {
		return 0, false
	}
	startRaw, endRaw, found := strings.Cut(span, "-")
	if !found {
		return 0, false
	}
	start, errStart := strconv.ParseInt(startRaw, 10, 64)
	end, errEnd := strconv.ParseInt(endRaw, 10, 64)
	if errStart != nil || errEnd != nil || start < 0 || end < start {
		return 0, false
	}
	return end - start + 1, true
}

func (writer *countingWriter) noteSize() {
	if writer.sized || writer.onTotal == nil {
		return
	}
	writer.sized = true
	if total := parseResponseTotalSize(writer.status, writer.Header()); total > 0 {
		writer.onTotal(total)
	}
}

func (writer *countingWriter) WriteHeader(code int) {
	if writer.status == 0 {
		writer.status = code
		writer.noteSize()
	}
	writer.ResponseWriter.WriteHeader(code)
}

func (writer *countingWriter) recordSent(n int64) {
	if n <= 0 || (writer.status != http.StatusOK && writer.status != http.StatusPartialContent) {
		return
	}
	if !writer.firstByte {
		writer.firstByte = true
		if writer.onFirstByte != nil && !writer.startedAt.IsZero() {
			if ms := time.Since(writer.startedAt).Milliseconds(); ms >= 0 {
				writer.onFirstByte(max(ms, 1))
			}
		}
	}
	writer.sent += n
	// Reporting takes the tracker's lock; once a second is enough for a
	// live view and keeps big copies fast.
	if now := time.Now(); now.Sub(writer.last) >= time.Second {
		writer.last = now
		if writer.report != nil {
			writer.report(writer.sent, false)
		}
	}
}

// playerClosed reports a write that failed because the player closed the
// connection, not because the file could not be read. The handler can learn
// this before net/http cancels the request.
func playerClosed(err error) bool {
	return errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET)
}

func (writer *countingWriter) noteWriteError(err error) {
	writer.writeFailed = true
	writer.disconnected = writer.disconnected || playerClosed(err)
}

// outcome is what admit's final report needs to know about this transfer.
func (writer *countingWriter) outcome() playbackTransferOutcome {
	return playbackTransferOutcome{completed: writer.completed(), disconnected: writer.disconnected}
}

func (writer *countingWriter) Write(data []byte) (int, error) {
	if writer.status == 0 {
		writer.status = http.StatusOK
		writer.noteSize()
	}
	if writer.ctx != nil && writer.ctx.Err() != nil {
		return 0, writer.ctx.Err()
	}
	if !writer.firstByte && writer.onFirstByte != nil && len(data) > 1 && (writer.status == http.StatusOK || writer.status == http.StatusPartialContent) {
		n, err := writer.Write(data[:1])
		if err != nil {
			return n, err
		}
		if n != 1 {
			return n, io.ErrShortWrite
		}
		m, err := writer.Write(data[1:])
		return n + m, err
	}
	n, err := writer.ResponseWriter.Write(data)
	if err != nil {
		writer.noteWriteError(err)
	}
	writer.recordSent(int64(n))
	return n, err
}

// countingSendfileChunk bounds each zero-copy sendfile(2) slice so live
// bitrate and progress stay responsive (~1 s) without falling back to
// userspace 32 KiB copies on 4K remux streams.
const countingSendfileChunk int64 = 4 << 20

// countingOnlyWriter hides ReadFrom when falling back to io.Copy so we never
// recurse back into countingWriter.ReadFrom.
type countingOnlyWriter struct{ w *countingWriter }

func (c countingOnlyWriter) Write(p []byte) (int, error) { return c.w.Write(p) }

// ReadFrom restores Linux sendfile(2) zero-copy transfers for http.ServeContent
// while preserving TTFB, Content-Range total size, and live progress reporting.
// Go's net/sendfile_linux unwraps at most one *io.LimitedReader before checking
// for *os.File, so an incoming LimitedReader is unwrapped once before slicing.
func (writer *countingWriter) ReadFrom(src io.Reader) (int64, error) {
	if writer.status == 0 {
		writer.status = http.StatusOK
		writer.noteSize()
	}
	rf, ok := writer.ResponseWriter.(io.ReaderFrom)
	if !ok {
		return io.Copy(countingOnlyWriter{writer}, src)
	}
	var outerLimit *io.LimitedReader
	base := src
	remaining := int64(-1)
	if lr, isLimited := src.(*io.LimitedReader); isLimited {
		outerLimit = lr
		base = lr.R
		remaining = lr.N
	}
	var total int64
	for {
		if writer.ctx != nil && writer.ctx.Err() != nil {
			return total, writer.ctx.Err()
		}
		chunk := countingSendfileChunk
		// Timestamp the first accepted body byte, before copying a large block.
		if total == 0 && !writer.firstByte && writer.onFirstByte != nil {
			chunk = 1
		}
		if remaining >= 0 {
			if remaining == 0 {
				return total, nil
			}
			if remaining < chunk {
				chunk = remaining
			}
		}
		lr := &io.LimitedReader{R: base, N: chunk}
		n, err := rf.ReadFrom(lr)
		if n > 0 {
			total += n
			if outerLimit != nil {
				outerLimit.N -= n
				remaining -= n
			}
			writer.recordSent(n)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			writer.noteWriteError(err)
			return total, err
		}
		if n < chunk {
			return total, nil
		}
	}
}

func (writer *countingWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *countingWriter) Flush() {
	if flusher, ok := writer.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
