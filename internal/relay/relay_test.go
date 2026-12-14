package relay

import (
	"bytes"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var video = func() []byte {
	data := make([]byte, 3<<20)
	_, _ = rand.Read(data)
	return data
}()

// upstream serves video with Range support. While cut is set, the next video
// answer stops after cutAfter bytes and the server is "down" for a moment.
type upstream struct {
	cutAfter   atomic.Int64
	down       atomic.Bool
	modified   time.Time
	content    []byte
	videoCalls atomic.Int32
	ranges     sync.Map
}

func (u *upstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if u.down.Load() {
		http.Error(w, "bad gateway", http.StatusBadGateway) // what Cosmos answers while the container restarts
		return
	}
	switch r.URL.Path {
	case "/tok/manifest.json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"mm","forwarded":"` + r.Header.Get("X-Forwarded-For") + `"}`))
	case "/tok/usenet/abc":
		call := u.videoCalls.Add(1)
		u.ranges.Store(call, r.Header.Get("Range"))
		if cut := u.cutAfter.Swap(0); cut > 0 {
			// Answer like http.ServeContent would, then die mid-body.
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Last-Modified", u.modified.UTC().Format(http.TimeFormat))
			w.Header().Set("Content-Length", strconv.Itoa(len(u.content)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(u.content[:cut])
			w.(http.Flusher).Flush()
			u.down.Store(true)
			go func() { time.Sleep(300 * time.Millisecond); u.down.Store(false) }()
			conn, _, _ := http.NewResponseController(w).Hijack()
			_ = conn.Close()
			return
		}
		http.ServeContent(w, r, "video.mkv", u.modified, bytes.NewReader(u.content))
	default:
		http.NotFound(w, r)
	}
}

func relayFor(t *testing.T, up http.Handler) (*httptest.Server, *httptest.Server) {
	t.Helper()
	backend := httptest.NewServer(up)
	t.Cleanup(backend.Close)
	target, _ := url.Parse(backend.URL)
	proxy := New(target)
	proxy.Window = 5 * time.Second
	proxy.retryEvery = 50 * time.Millisecond
	front := httptest.NewServer(proxy)
	t.Cleanup(front.Close)
	return front, backend
}

func TestAVideoCutOffByARestartContinuesFromTheSameByte(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	up.cutAfter.Store(1 << 20)
	front, _ := relayFor(t, up)
	response, err := http.Get(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read after %d bytes: %v", len(got), err)
	}
	if !bytes.Equal(got, video) {
		t.Fatalf("got %d bytes, want the same %d bytes", len(got), len(video))
	}
	if second, _ := up.ranges.Load(int32(2)); second != "bytes=1048576-3145727" {
		t.Fatalf("resume range = %v", second)
	}
}

func TestAPlayersRangeRequestResumesInsideItsRange(t *testing.T) {
	up := &upstream{modified: time.Now(), content: video}
	front, _ := relayFor(t, up)
	request, _ := http.NewRequest(http.MethodGet, front.URL+"/tok/usenet/abc", nil)
	request.Header.Set("Range", "bytes=1000-1999999")
	// First call answers the range normally but dies part way.
	cutting := &rangeCutter{upstream: up, cutAfter: 500000}
	front2, _ := relayFor(t, cutting)
	request.URL, _ = url.Parse(front2.URL + "/tok/usenet/abc")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusPartialContent || !bytes.Equal(got, video[1000:2000000]) {
		t.Fatalf("status %d, %d bytes", response.StatusCode, len(got))
	}
}

// rangeCutter serves a 206 that dies after cutAfter bytes once.
type rangeCutter struct {
	upstream *upstream
	cutAfter int
	once     atomic.Bool
}

func (c *rangeCutter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c.once.CompareAndSwap(false, true) {
		recorder := httptest.NewRecorder()
		http.ServeContent(recorder, r, "video.mkv", c.upstream.modified, bytes.NewReader(c.upstream.content))
		for key, values := range recorder.Header() {
			w.Header()[key] = values
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes()[:c.cutAfter])
		w.(http.Flusher).Flush()
		conn, _, _ := http.NewResponseController(w).Hijack()
		_ = conn.Close()
		return
	}
	http.ServeContent(w, r, "video.mkv", c.upstream.modified, bytes.NewReader(c.upstream.content))
}

func TestADifferentFileIsNeverSplicedIn(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	up.cutAfter.Store(1 << 20)
	swapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if up.videoCalls.Load() >= 1 && !up.down.Load() && r.Header.Get("Range") != "" {
			// After the restart the same address points at another file.
			http.ServeContent(w, r, "other.mkv", time.Now(), bytes.NewReader(append([]byte(nil), video[:len(video)-10]...)))
			return
		}
		up.ServeHTTP(w, r)
	})
	front, _ := relayFor(t, swapped)
	response, err := http.Get(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got, _ := io.ReadAll(response.Body)
	if len(got) != 1<<20 {
		t.Fatalf("got %d bytes; want the stream to stop at the cut (1 MiB)", len(got))
	}
}

func TestRequestsWaitForMediaManagerToComeBack(t *testing.T) {
	up := &upstream{content: video}
	up.down.Store(true)
	go func() { time.Sleep(400 * time.Millisecond); up.down.Store(false) }()
	front, _ := relayFor(t, up)
	request, _ := http.NewRequest(http.MethodGet, front.URL+"/tok/manifest.json", nil)
	request.Header.Set("X-Forwarded-For", "203.0.113.9")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"forwarded":"203.0.113.9"`) {
		t.Fatalf("status %d body %s", response.StatusCode, body)
	}
}

func TestAPostIsNotRepeatedOnceItMayHaveArrived(t *testing.T) {
	var posts atomic.Int32
	front, _ := relayFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	response, err := http.Post(front.URL+"/tok/min-side", "application/x-www-form-urlencoded", strings.NewReader("action=report"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if posts.Load() != 1 || response.StatusCode != http.StatusBadGateway {
		t.Fatalf("posts = %d, status %d", posts.Load(), response.StatusCode)
	}
}

func TestAPostWaitsWhileTheConnectionIsRefused(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close() // nothing listens: connection refused
	target, _ := url.Parse("http://" + address)
	proxy := New(target)
	proxy.Window = 5 * time.Second
	proxy.retryEvery = 50 * time.Millisecond
	front := httptest.NewServer(proxy)
	defer front.Close()
	go func() {
		time.Sleep(300 * time.Millisecond)
		back, err := net.Listen("tcp", address)
		if err != nil {
			return
		}
		_ = http.Serve(back, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			_, _ = w.Write(body)
		}))
	}()
	response, err := http.Post(front.URL+"/tok/min-side", "text/plain", strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if string(body) != "hello" {
		t.Fatalf("body = %q", body)
	}
}
