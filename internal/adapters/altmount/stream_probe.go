package altmount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// StreamProbe describes small reads, never a guarantee about the whole file.
type StreamProbe struct {
	Status  string `json:"status"`
	Samples int    `json:"samples"`
}

func ValidStreamPath(value string) bool {
	return strings.HasPrefix(value, "/") && value != "/" && path.Clean(value) == value && !hasControl(value) && !strings.Contains(value, "\\")
}

// Probe reads at most three 512-byte ranges. The HTTP context cancels actual
// AltMount/NNTP reads; no FUSE goroutine or full-file download is started.
func (client *StreamClient) Probe(ctx context.Context, filePath string) StreamProbe {
	result := StreamProbe{Status: "unavailable"}
	if !ValidStreamPath(filePath) {
		return result
	}
	total, err := client.probeRange(ctx, filePath, 0, 511, 0)
	if err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			result.Status = "incomplete"
		}
		return result
	}
	result.Samples++
	seen := map[int64]bool{0: true}
	for _, offset := range []int64{total / 3, 2 * (total / 3)} {
		if seen[offset] {
			continue
		}
		seen[offset] = true
		end := min(offset+511, total-1)
		if _, err = client.probeRange(ctx, filePath, offset, end, total); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				result.Status = "incomplete"
			}
			return result
		}
		result.Samples++
	}
	result.Status = "sampled"
	return result
}

func (client *StreamClient) probeRange(ctx context.Context, filePath string, start, end, knownTotal int64) (int64, error) {
	endpoint := client.base.JoinPath("/api/files/stream")
	digest := sha256.Sum256([]byte(client.apiKey))
	endpoint.RawQuery = url.Values{"path": {filePath}, "download_key": {hex.EncodeToString(digest[:])}}.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return 0, ErrStreamResponse
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	request.Header.Set("Accept-Encoding", "identity")
	response, err := client.http.Do(request)
	if err != nil {
		return 0, ErrStreamResponse
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusPartialContent {
		return 0, ErrStreamResponse
	}
	value := response.Header.Get("Content-Range")
	var a, b, total int64
	if _, err = fmt.Sscanf(value, "bytes %d-%d/%d", &a, &b, &total); err != nil || value != fmt.Sprintf("bytes %d-%d/%d", a, b, total) || a != start || total <= 0 || b != min(end, total-1) || b < a || knownTotal != 0 && total != knownTotal {
		return 0, ErrStreamResponse
	}
	want := b - a + 1
	if raw := response.Header.Get("Content-Length"); raw != "" && raw != strconv.FormatInt(want, 10) {
		return 0, ErrStreamResponse
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 513))
	if ctx.Err() != nil {
		return 0, ErrStreamResponse
	}
	if len(body) < int(want) {
		return 0, io.ErrUnexpectedEOF
	}
	if err != nil || len(body) != int(want) {
		return 0, ErrStreamResponse
	}
	return total, nil
}
