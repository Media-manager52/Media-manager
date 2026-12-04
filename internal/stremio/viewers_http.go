package stremio

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
)

// tokenRewriter buffers a text answer (JSON, HTML, plain text) and writes it
// with the profile token replaced by the viewer's token, so every address a
// viewer gets back keeps naming that viewer. Media and images pass through
// untouched.
type tokenRewriter struct {
	http.ResponseWriter
	from, to    string
	status      int
	buffering   bool
	wroteHeader bool
	body        bytes.Buffer
}

func (writer *tokenRewriter) WriteHeader(status int) {
	if writer.wroteHeader {
		return
	}
	writer.wroteHeader = true
	writer.status = status
	contentType := writer.Header().Get("Content-Type")
	writer.buffering = strings.HasPrefix(contentType, "application/json") || strings.HasPrefix(contentType, "text/")
	if !writer.buffering {
		writer.ResponseWriter.WriteHeader(status)
	}
}

func (writer *tokenRewriter) Write(data []byte) (int, error) {
	if !writer.wroteHeader {
		if writer.Header().Get("Content-Type") == "" {
			writer.Header().Set("Content-Type", http.DetectContentType(data))
		}
		writer.WriteHeader(http.StatusOK)
	}
	if writer.buffering {
		return writer.body.Write(data)
	}
	return writer.ResponseWriter.Write(data)
}

// finish writes the buffered, rewritten answer.
func (writer *tokenRewriter) finish() {
	if !writer.wroteHeader {
		writer.WriteHeader(http.StatusOK)
	}
	if !writer.buffering {
		return
	}
	body := bytes.ReplaceAll(writer.body.Bytes(), []byte(writer.from), []byte(writer.to))
	writer.Header().Del("Content-Length")
	writer.Header().Set("Content-Length", strconv.Itoa(len(body)))
	writer.ResponseWriter.WriteHeader(writer.status)
	_, _ = writer.ResponseWriter.Write(body)
}

func (writer *tokenRewriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

// Flush keeps streaming answers streaming when nothing is buffered.
func (writer *tokenRewriter) Flush() {
	if flusher, ok := writer.ResponseWriter.(http.Flusher); ok && !writer.buffering {
		flusher.Flush()
	}
}

// isMediaPath reports whether a path (after the token) serves video bytes.
func isMediaPath(rest string) bool {
	for _, prefix := range []string{"play/", "usenet/", "share/"} {
		if strings.HasPrefix(rest, prefix) {
			return true
		}
	}
	return false
}
