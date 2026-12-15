// Package relay is a small, rarely changed proxy in front of the built-in
// Stremio/Nuvio addon. When Media Manager restarts (an update), the relay
// keeps the viewer's connection open: requests wait for Media Manager to come
// back instead of failing, and a video that was cut off continues from the
// exact byte it reached, with a Range request for the rest. The viewer sees
// at most a short pause, which the player's buffer often hides.
//
// The relay keeps no state and never changes what Media Manager answers. It
// only resumes a video when the new answer is provably the same file: a 206
// that starts at the next byte and reports the same total size (and the same
// ETag or Last-Modified when the first answer had one).
package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Relay forwards requests to Upstream and rides out its restarts.
type Relay struct {
	// Upstream is the addon's address, for example http://127.0.0.1:28095.
	Upstream *url.URL
	// Window is how long the relay waits for Media Manager to come back.
	Window time.Duration
	// Client talks to the upstream; nil uses a default without timeouts on
	// the body (videos stream for hours).
	Client *http.Client
	// Log reports resumes; nil is silent.
	Log *slog.Logger
	// retryEvery is the pause between attempts (tests shorten it).
	retryEvery time.Duration

	clientOnce   sync.Once
	sharedClient *http.Client
}

// New returns a relay for upstream with a 2-minute window.
func New(upstream *url.URL) *Relay {
	return &Relay{Upstream: upstream, Window: 2 * time.Minute, retryEvery: time.Second}
}

// maxReplayBody bounds a request body kept for a retry (Min side forms).
const maxReplayBody = 64 << 10

var hopHeaders = []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

func (relay *Relay) client() *http.Client {
	if relay.Client != nil {
		return relay.Client
	}
	relay.clientOnce.Do(func() {
		relay.sharedClient = &http.Client{
			Transport: &http.Transport{
				Proxy:                 nil,
				DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				MaxIdleConnsPerHost:   64,
				IdleConnTimeout:       90 * time.Second,
				ResponseHeaderTimeout: 10 * time.Minute, // a first stream can wait for a download
				DisableCompression:    true,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	})
	return relay.sharedClient
}

func (relay *Relay) every() time.Duration {
	if relay.retryEvery > 0 {
		return relay.retryEvery
	}
	return time.Second
}

// ServeHTTP forwards one request.
func (relay *Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxReplayBody+1))
		if err != nil || len(raw) > maxReplayBody {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		body = raw
	}
	deadline := time.Now().Add(relay.Window)
	response, err := relay.send(r, body, r.Header.Get("Range"), deadline)
	if err != nil {
		if r.Context().Err() == nil {
			http.Error(w, "Media Manager svarer ikke lige nu. Prøv igen om lidt.", http.StatusBadGateway)
		}
		return
	}
	defer response.Body.Close()
	for _, name := range hopHeaders {
		response.Header.Del(name)
	}
	for key, values := range response.Header {
		w.Header()[key] = values
	}
	w.WriteHeader(response.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	relay.copyBody(w, r, response)
}

// send makes the upstream request, retrying until deadline while Media
// Manager is away. Only GET and HEAD are retried after the request may have
// reached it; other methods only when the connection was refused.
func (relay *Relay) send(r *http.Request, body []byte, rangeHeader string, deadline time.Time) (*http.Response, error) {
	target := *relay.Upstream
	target.Path = strings.TrimSuffix(relay.Upstream.Path, "/") + r.URL.Path
	target.RawPath = ""
	target.RawQuery = r.URL.RawQuery
	idempotent := r.Method == http.MethodGet || r.Method == http.MethodHead
	for {
		out, err := http.NewRequestWithContext(r.Context(), r.Method, target.String(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		out.Header = r.Header.Clone()
		for _, name := range hopHeaders {
			out.Header.Del(name)
		}
		out.Header.Del("Range")
		if rangeHeader != "" {
			out.Header.Set("Range", rangeHeader)
		}
		out.Host = r.Host
		if body == nil {
			out.Body = http.NoBody
		}
		response, err := relay.client().Do(out)
		switch {
		case err == nil && !(idempotent && restarting(response.StatusCode)):
			return response, nil
		case err == nil:
			response.Body.Close()
		case !idempotent && !refused(err):
			return nil, err
		}
		if r.Context().Err() != nil || time.Now().After(deadline) {
			if err == nil {
				err = errors.New("upstream still restarting")
			}
			return nil, err
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(relay.every()):
		}
	}
}

// restarting is a gateway answer from Cosmos or Docker while the addon is away.
func restarting(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func refused(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// span is the byte range a video answer covers.
type span struct {
	start, end, total int64 // end is inclusive; total is the file size
}

func parseSpan(response *http.Response) (span, bool) {
	switch response.StatusCode {
	case http.StatusOK:
		if response.ContentLength <= 0 {
			return span{}, false
		}
		return span{0, response.ContentLength - 1, response.ContentLength}, true
	case http.StatusPartialContent:
		var s span
		if _, err := fmt.Sscanf(response.Header.Get("Content-Range"), "bytes %d-%d/%d", &s.start, &s.end, &s.total); err != nil || s.end < s.start || s.total <= s.end {
			return span{}, false
		}
		return s, true
	}
	return span{}, false
}

// copyBody streams the answer; when a video is cut off it asks the upstream
// for the rest and continues, as long as it is the same file.
func (relay *Relay) copyBody(w http.ResponseWriter, r *http.Request, response *http.Response) {
	whole, resumable := parseSpan(response)
	resumable = resumable && r.Method == http.MethodGet && strings.Contains(response.Header.Get("Accept-Ranges")+response.Header.Get("Content-Range"), "bytes")
	etag, modified := response.Header.Get("ETag"), response.Header.Get("Last-Modified")
	buffer := make([]byte, 256<<10)
	next := whole.start
	source := response.Body
	// ServeHTTP closes the first response body; a resumed body replaces it
	// and must be closed here when the stream ends.
	defer func() {
		if source != response.Body {
			source.Close()
		}
	}()
	controller := http.NewResponseController(w)
	for {
		n, readErr := source.Read(buffer)
		if n > 0 {
			if _, err := w.Write(buffer[:n]); err != nil {
				return // the viewer went away
			}
			next += int64(n)
		}
		if readErr == nil {
			continue
		}
		if !resumable || (errors.Is(readErr, io.EOF) && next > whole.end) || r.Context().Err() != nil {
			return
		}
		_ = controller.Flush()
		// Cut off before the end: Media Manager stopped. Ask for the rest.
		cutAt := time.Now()
		rest, err := relay.send(r, nil, fmt.Sprintf("bytes=%d-%d", next, whole.end), time.Now().Add(relay.Window))
		if err != nil {
			return
		}
		got, ok := parseSpan(rest)
		same := ok && rest.StatusCode == http.StatusPartialContent && got.start == next && got.total == whole.total &&
			(etag == "" || rest.Header.Get("ETag") == etag) && (modified == "" || rest.Header.Get("Last-Modified") == modified)
		if !same {
			rest.Body.Close()
			if relay.Log != nil {
				relay.Log.Warn("stream relay: Media Manager answered with another file; stopping the stream")
			}
			return
		}
		if source != response.Body {
			source.Close()
		}
		source = rest.Body
		whole.end = got.end
		if relay.Log != nil {
			relay.Log.Info("stream relay: resumed a stream", "after", time.Since(cutAt).Round(100*time.Millisecond), "at_byte", next)
		}
	}
}

// Serve runs the relay until ctx ends.
func Serve(ctx context.Context, listen string, relay *Relay) error {
	server := &http.Server{Addr: listen, Handler: relay, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ParseDuration reads a window such as "120s", falling back to def.
func ParseDuration(value string, def time.Duration) time.Duration {
	if value == "" {
		return def
	}
	if d, err := time.ParseDuration(value); err == nil && d > 0 {
		return d
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	return def
}
