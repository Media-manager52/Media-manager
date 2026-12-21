package altmount

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// StreamClient prepares one NZB for immediate playback through AltMount's
// POST /api/nzb/streams endpoint. Unlike the queue API, that endpoint accepts
// only AltMount's API key, so the key stays in Media Manager and the caller
// receives nothing but the prepared file's path on the read-only mount.
type StreamClient struct {
	base   *url.URL
	apiKey string
	http   *http.Client
}

// StreamRequest is one NZB to prepare.
type StreamRequest struct {
	Filename string
	NZB      []byte
	Category string
	// Timeout is how long AltMount may spend making the file readable.
	Timeout time.Duration
	// Season and Episode select one episode from a season pack; zero for a
	// movie.
	Season  int
	Episode int
}

// PreparedStream is the playable file AltMount prepared. Path is relative to
// AltMount's mount root and always starts with "/".
type PreparedStream struct {
	Path        string `json:"path"`
	Name        string `json:"name,omitempty"`
	QueueItemID int64  `json:"queue_item_id,omitempty"`
	Cached      bool   `json:"cached"`
}

var (
	// ErrStreamArticlesMissing means the release can never play: its Usenet
	// articles are gone or it holds no playable file.
	ErrStreamArticlesMissing = errors.New("AltMount reports the release's articles are missing")
	// ErrStreamAmbiguous means AltMount found zero or several videos; one is
	// never picked arbitrarily.
	ErrStreamAmbiguous = errors.New("AltMount did not identify exactly one playable video")
	// ErrStreamReleaseFailed means AltMount processed this release and said it
	// failed, without proof that every later attempt must fail too. It is about
	// the release, never about AltMount being unavailable.
	ErrStreamReleaseFailed = errors.New("AltMount could not open the release")
	ErrStreamResponse      = errors.New("AltMount returned an invalid stream response")
)

// NoStreamsError is ErrStreamAmbiguous for a finished import that offered no
// video at all for the request: it holds no video, or not the asked episode.
// QueueItemID finds the import (StoragePath).
type NoStreamsError struct{ QueueItemID int64 }

func (NoStreamsError) Error() string { return ErrStreamAmbiguous.Error() }
func (NoStreamsError) Unwrap() error { return ErrStreamAmbiguous }

// deadReleaseMarkers are AltMount failure texts that mean the release itself is
// unusable, so retrying the same NZB can never succeed.
var deadReleaseMarkers = []string{
	"no such article",
	"total size is zero",
	"fast-fail segment check failed",
	"missing segments",
	"contains only par2",
	"contains no valid files",
	"on any of the configured usenet providers",
	"segments cover only",
	"is truncated: followed",
	"compressed media files are not supported",
	"archive encrypted",
	"bad header crc",
	"no files with allowed extensions found",
	"does not match allowed extensions",
}

// failedReleaseMarkers are AltMount failure texts about the release itself
// that another attempt has been seen to survive. AltMount's own "processing
// failed" is not one of them: it also wraps faults that are not the release's.
var failedReleaseMarkers = []string{
	"all files failed validation",
	"failed to iterate rar archive",
	"rardecode:",
	"incomplete nzb data",
	"failed to parse nzb file",
}

// outageMarkers are failure texts about AltMount or its news servers. They win
// over both lists above: an outage says nothing about the release.
var outageMarkers = []string{
	"inconclusive",
	"connection pool",
	"context deadline exceeded",
	"context canceled",
	"connection refused",
	"connection reset",
	"too many connections",
	"broken pipe",
	"no such host",
	"dial tcp",
	"i/o timeout",
	"tls:",
	"authentication",
	"no space left",
	"database is locked",
}

// NewStreamClient validates the AltMount origin and API key.
func NewStreamClient(baseURL, apiKey string, allowHTTP bool, transport http.RoundTripper) (*StreamClient, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || (base.Scheme != "https" && !(allowHTTP && base.Scheme == "http")) {
		return nil, ErrInvalidConfig
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" || hasControl(apiKey) {
		return nil, ErrInvalidConfig
	}
	if transport == nil {
		transport = http.DefaultTransport
	}
	base.Path = ""
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("AltMount redirects are disabled") }}
	return &StreamClient{base: base, apiKey: apiKey, http: client}, nil
}

// Prepare uploads the NZB and waits until AltMount can serve its one video.
func (client *StreamClient) Prepare(ctx context.Context, request StreamRequest) (PreparedStream, error) {
	if !strings.HasSuffix(strings.ToLower(request.Filename), ".nzb") || strings.ContainsAny(request.Filename, "/\\") || hasControl(request.Filename) || len(request.NZB) == 0 || int64(len(request.NZB)) > maximumUploadSize || hasControl(request.Category) || request.Season < 0 || request.Episode < 0 {
		return PreparedStream{}, ErrInvalidUpload
	}
	timeout := int(request.Timeout / time.Second)
	if timeout < 1 {
		timeout = 100
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", request.Filename)
	if err != nil {
		return PreparedStream{}, err
	}
	if _, err := file.Write(request.NZB); err != nil {
		return PreparedStream{}, err
	}
	fields := [][2]string{{"timeout", strconv.Itoa(timeout)}, {"category", request.Category}, {"season", strconv.Itoa(request.Season)}, {"episode", strconv.Itoa(request.Episode)}}
	for _, field := range fields {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return PreparedStream{}, err
		}
	}
	if err := form.Close(); err != nil {
		return PreparedStream{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, client.base.JoinPath("/api/nzb/streams").String(), &body)
	if err != nil {
		return PreparedStream{}, err
	}
	httpRequest.Header.Set("X-Api-Key", client.apiKey)
	httpRequest.Header.Set("Content-Type", form.FormDataContentType())
	response, err := client.http.Do(httpRequest)
	if err != nil {
		return PreparedStream{}, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil {
		return PreparedStream{}, err
	}
	if len(payload) > 1<<20 {
		return PreparedStream{}, ErrResponseLimit
	}
	if response.StatusCode != http.StatusOK {
		if deadRelease(string(payload)) {
			return PreparedStream{}, fmt.Errorf("%w (HTTP %d)", ErrStreamArticlesMissing, response.StatusCode)
		}
		if response.StatusCode == http.StatusInternalServerError && containsAny(string(payload), failedReleaseMarkers) && !containsAny(string(payload), outageMarkers) {
			// AltMount answers 500 for a release it could not process, the
			// same status as its own faults: only the text tells them apart.
			return PreparedStream{}, fmt.Errorf("%w: %s", ErrStreamReleaseFailed, streamErrorMessage(payload))
		}
		return PreparedStream{}, APIError{StatusCode: response.StatusCode, Message: streamErrorMessage(payload)}
	}
	var result struct {
		Streams     []altmountStream `json:"streams"`
		QueueItemID int64            `json:"_queue_item_id"`
		Cached      bool             `json:"_cached"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return PreparedStream{}, ErrStreamResponse
	}
	if len(result.Streams) == 0 {
		return PreparedStream{}, NoStreamsError{QueueItemID: result.QueueItemID}
	}
	selected, err := selectMainStream(result.Streams)
	if err != nil {
		return PreparedStream{}, err
	}
	return PreparedStream{Path: selected.path, Name: selected.name, QueueItemID: result.QueueItemID, Cached: result.Cached}, nil
}

// StoragePath returns where AltMount put a finished import, as an absolute
// path from its mount root, or "" when the import is unknown or unfinished.
func (client *StreamClient) StoragePath(ctx context.Context, queueItemID int64) (string, error) {
	if queueItemID <= 0 {
		return "", nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.base.JoinPath("/api/queue", strconv.FormatInt(queueItemID, 10)).String(), nil)
	if err != nil {
		return "", ErrStreamResponse
	}
	request.Header.Set("X-Api-Key", client.apiKey)
	request.Header.Set("Accept", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if response.StatusCode != http.StatusOK {
		return "", APIError{StatusCode: response.StatusCode}
	}
	var envelope struct {
		Data struct {
			Status      string `json:"status"`
			StoragePath string `json:"storage_path"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return "", ErrStreamResponse
	}
	if envelope.Data.Status != "completed" || !ValidStreamPath(envelope.Data.StoragePath) {
		return "", nil
	}
	return envelope.Data.StoragePath, nil
}

type altmountStream struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

type resolvedStream struct {
	path string
	name string
}

var streamExtraToken = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(samples?|trailers?|featurettes?|extras?)(?:$|[^a-z0-9])`)

func selectMainStream(streams []altmountStream) (resolvedStream, error) {
	if len(streams) == 0 {
		return resolvedStream{}, ErrStreamAmbiguous
	}
	resolved := make([]resolvedStream, 0, len(streams))
	for _, s := range streams {
		prepared, ok := streamPath(s.URL)
		if !ok {
			return resolvedStream{}, ErrStreamResponse
		}
		resolved = append(resolved, resolvedStream{path: prepared, name: s.Name})
	}
	if len(resolved) == 1 {
		return resolved[0], nil
	}
	commonParts := commonStreamDirParts(resolved)
	var main []resolvedStream
	for _, s := range resolved {
		if !isExtraStream(s, commonParts) {
			main = append(main, s)
		}
	}
	if len(main) != 1 {
		return resolvedStream{}, ErrStreamAmbiguous
	}
	return main[0], nil
}

func commonStreamDirParts(streams []resolvedStream) []string {
	dirParts := func(p string) []string {
		dir := strings.Trim(path.Dir(p), "/")
		if dir == "" || dir == "." {
			return nil
		}
		return strings.Split(dir, "/")
	}
	parts := dirParts(streams[0].path)
	for _, s := range streams[1:] {
		other := dirParts(s.path)
		n := min(len(parts), len(other))
		i := 0
		for i < n && parts[i] == other[i] {
			i++
		}
		parts = parts[:i]
	}
	return parts
}

func isExtraStreamDir(segment string) bool {
	switch strings.ToLower(strings.TrimSpace(segment)) {
	case "sample", "samples", "trailer", "trailers", "extra", "extras", "featurette", "featurettes":
		return true
	}
	return false
}

func isExtraStream(s resolvedStream, commonParts []string) bool {
	var releaseDir string
	if len(commonParts) > 0 {
		releaseDir = commonParts[len(commonParts)-1]
	}
	baseline := extraTokenCounts(releaseDir)
	dir := strings.Trim(path.Dir(s.path), "/")
	if dir != "" && dir != "." {
		segments := strings.Split(dir, "/")
		for i, segment := range segments {
			if isExtraStreamDir(segment) {
				return true
			}
			if i >= len(commonParts) && hasExtraTokenBeyond(segment, baseline) {
				return true
			}
		}
	}
	base := path.Base(s.path)
	if hasExtraTokenBeyond(strings.TrimSuffix(base, path.Ext(base)), baseline) {
		return true
	}
	if name := strings.TrimSpace(s.name); name != "" {
		if hasExtraTokenBeyond(strings.TrimSuffix(path.Base(name), path.Ext(name)), baseline) {
			return true
		}
	}
	return false
}

func extraTokenCounts(text string) map[string]int {
	counts := map[string]int{}
	for _, match := range streamExtraToken.FindAllStringSubmatch(text, -1) {
		key := strings.TrimSuffix(strings.ToLower(match[1]), "s")
		counts[key]++
	}
	return counts
}

func hasExtraTokenBeyond(text string, baseline map[string]int) bool {
	for key, count := range extraTokenCounts(text) {
		if count > baseline[key] {
			return true
		}
	}
	return false
}

// streamPath extracts the mount-relative file path from AltMount's stream URL
// (/api/files/stream?path=...&download_key=...). The download key is dropped.
func streamPath(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Path != "/api/files/stream" {
		return "", false
	}
	value := parsed.Query().Get("path")
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	if value == "/" || hasControl(value) || path.Clean(value) != value {
		return "", false
	}
	for _, part := range strings.Split(value, "/") {
		if part == ".." {
			return "", false
		}
	}
	return value, true
}

func deadRelease(detail string) bool {
	return containsAny(detail, deadReleaseMarkers) && !containsAny(detail, outageMarkers)
}

func containsAny(detail string, markers []string) bool {
	detail = strings.ToLower(detail)
	for _, marker := range markers {
		if strings.Contains(detail, marker) {
			return true
		}
	}
	return false
}

// streamErrorMessage keeps AltMount's own short error text for logs and
// operators, never the request.
func streamErrorMessage(payload []byte) string {
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Details string `json:"details"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(payload, &envelope) == nil {
		message := strings.TrimSpace(strings.Join([]string{envelope.Error.Message, envelope.Error.Details, envelope.Message}, " "))
		if len(message) > 300 {
			message = message[:300]
		}
		return message
	}
	return ""
}
