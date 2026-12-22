package stremio

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func logProfileRequests(tokens func() []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK, started: time.Now(), expected: -1, firstWriteMS: -1}
		defer func() {
			if r.URL.Path == "/healthz" {
				return
			}
			redacted := r.URL.Path
			for _, token := range tokens() {
				if token != "" {
					redacted = strings.ReplaceAll(redacted, token, "<token>")
				}
			}
			duration := time.Since(recorder.started).Round(time.Millisecond)
			if strings.Contains(r.URL.Path, "/play/") || strings.Contains(r.URL.Path, "/usenet/") || strings.Contains(r.URL.Path, "/share/") {
				logf("%s %s %d %s bytes=%d expected=%d first_write_ms=%d transfer=%s content_range=%q", r.Method, redacted, recorder.status, duration, recorder.bytes, recorder.expected, recorder.firstWriteMS, recorder.transferResult(r), recorder.contentRange)
				return
			}
			logf("%s %s %d %s", r.Method, redacted, recorder.status, duration)
		}()
		next.ServeHTTP(recorder, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status       int
	wroteHeader  bool
	started      time.Time
	bytes        int64
	expected     int64
	firstWriteMS int64
	wroteBody    bool
	writeFailed  bool
	disconnected bool // playerClosed
	contentRange string
}

func (recorder *statusRecorder) WriteHeader(status int) {
	if status >= 100 && status < 200 {
		recorder.ResponseWriter.WriteHeader(status)
		return
	}
	if recorder.wroteHeader {
		return
	}
	recorder.wroteHeader = true
	recorder.status = status
	recorder.expected = -1
	if length, err := strconv.ParseInt(recorder.Header().Get("Content-Length"), 10, 64); err == nil && length >= 0 {
		recorder.expected = length
	}
	recorder.contentRange = recorder.Header().Get("Content-Range")
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *statusRecorder) Write(body []byte) (int, error) {
	if !recorder.wroteHeader {
		recorder.WriteHeader(http.StatusOK)
	}
	if len(body) > 0 && !recorder.wroteBody {
		recorder.firstWriteMS = time.Since(recorder.started).Milliseconds()
		recorder.wroteBody = true
	}
	n, err := recorder.ResponseWriter.Write(body)
	recorder.bytes += int64(n)
	recorder.noteWriteError(err)
	return n, err
}

func (recorder *statusRecorder) noteWriteError(err error) {
	if err != nil && err != io.EOF {
		recorder.writeFailed = true
		recorder.disconnected = recorder.disconnected || playerClosed(err)
	}
}

func (recorder *statusRecorder) transferResult(r *http.Request) string {
	switch {
	case r.Method == http.MethodHead || recorder.status == http.StatusNotModified || recorder.status == http.StatusNoContent:
		return "no_body"
	case r.Context().Err() != nil || recorder.disconnected:
		return "client_closed"
	case recorder.writeFailed:
		return "write_failed"
	case recorder.expected >= 0 && recorder.bytes != recorder.expected:
		return "short"
	case recorder.status >= 400:
		return "http_error"
	case recorder.expected >= 0:
		return "complete"
	default:
		return "unknown_length"
	}
}

// Unwrap preserves http.ResponseController support for the underlying writer.
func (recorder *statusRecorder) Unwrap() http.ResponseWriter { return recorder.ResponseWriter }

// ReadFrom forwards file copies through request logging without masking sendfile.
func (recorder *statusRecorder) ReadFrom(src io.Reader) (int64, error) {
	rf, ok := recorder.ResponseWriter.(io.ReaderFrom)
	if !ok {
		return io.Copy(struct{ io.Writer }{recorder}, src)
	}
	if !recorder.wroteHeader {
		recorder.WriteHeader(http.StatusOK)
	}
	n, err := rf.ReadFrom(src)
	if n > 0 && !recorder.wroteBody {
		recorder.firstWriteMS = time.Since(recorder.started).Milliseconds()
		recorder.wroteBody = true
	}
	recorder.bytes += n
	recorder.noteWriteError(err)
	return n, err
}
