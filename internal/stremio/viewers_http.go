package stremio

import (
	"bytes"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// tokenRewriter buffers a text answer (JSON, HTML, plain text) and writes it
// with the profile token replaced by the viewer's token, also in a redirect, so
// every address a viewer gets back keeps naming that viewer. Media and images
// pass through untouched.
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
	if location := writer.Header().Get("Location"); location != "" {
		// The router's own redirects name the profile's shared address.
		writer.Header().Set("Location", string(writer.rename([]byte(location))))
	}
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

// rename puts the viewer's token where the profile's is.
func (writer *tokenRewriter) rename(text []byte) []byte {
	if pattern := encodedToken(writer.from); pattern != nil {
		return pattern.ReplaceAllLiteral(text, []byte(writer.to))
	}
	return bytes.ReplaceAll(text, []byte(writer.from), []byte(writer.to))
}

// encodedToken finds a token the owner chose with characters that an address,
// HTML and JSON may write in another way ("+" as %2B or &#43;). It is nil for
// the usual token, which reads the same everywhere.
func encodedToken(token string) *regexp.Regexp {
	if url.QueryEscape(token) == token {
		return nil
	}
	var pattern strings.Builder
	for _, char := range token {
		literal, percent := string(char), ""
		for _, part := range []byte(literal) {
			percent += fmt.Sprintf("%%(?i:%02x)", part)
		}
		forms := []string{percent, fmt.Sprintf("&#%d;", char), fmt.Sprintf(`\\u(?i:%04x)`, char)}
		if literal == `"` || literal == `\` {
			forms = append(forms, regexp.QuoteMeta(`\`+literal)) // JSON; before the character itself
		}
		forms = append(forms, regexp.QuoteMeta(html.EscapeString(literal)), regexp.QuoteMeta(literal))
		pattern.WriteString("(?:" + strings.Join(forms, "|") + ")")
	}
	return regexp.MustCompile(pattern.String())
}

// finish writes the buffered, rewritten answer.
func (writer *tokenRewriter) finish() {
	if !writer.wroteHeader {
		writer.WriteHeader(http.StatusOK)
	}
	if !writer.buffering {
		return
	}
	body := writer.rename(writer.body.Bytes())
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
