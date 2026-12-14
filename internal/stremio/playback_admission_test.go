package stremio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// An open range keeps its reservation until the response ends.
func TestConcurrentPlaybackAdmission(t *testing.T) {
	tr := newPlaybackTracker("")
	const viewers = 16
	const attempts = 12
	var admitted, refused atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range viewers {
		for j := range attempts {
			wg.Go(func() {
				v := requestViewer{Name: fmt.Sprintf("viewer-%d", i), Profile: "main", MaxConcurrentStreams: 2}
				title := fmt.Sprintf("film-%d", j)
				r := httptest.NewRequest("GET", "/play/"+title, nil)
				<-start
				_, code := tr.admit(playbackKey(v, "play/"+title), v, playbackInfo{Kind: "movie", Title: title}, r, 0, nil)
				switch code {
				case 0:
					admitted.Add(1)
				case http.StatusTooManyRequests:
					refused.Add(1)
				default:
					t.Errorf("unexpected admission status %d", code)
				}
			})
		}
	}
	close(start)
	wg.Wait()
	if admitted.Load() != viewers*2 || refused.Load() != viewers*(attempts-2) || tr.liveCount() != viewers*2 {
		t.Fatalf("admitted %d refused %d live %d", admitted.Load(), refused.Load(), tr.liveCount())
	}
}

func TestPlaybackLimitPausedResume(t *testing.T) {
	tr := newPlaybackTracker("")
	now := time.Now()
	tr.now = func() time.Time { return now }
	v := requestViewer{Name: "test", Profile: "main", MaxConcurrentStreams: 1}
	start := func(title, addr string) (func(int64, bool), int) {
		k := playbackKey(v, "play/"+title)
		r := httptest.NewRequest("GET", "/play/"+title, nil)
		r.RemoteAddr = addr
		var i playbackInfo
		if !tr.known(k) {
			i = playbackInfo{Title: title, Kind: "movie", SizeBytes: 128 << 20}
		}
		return tr.admit(k, v, i, r, 0, nil)
	}
	a, code := start("A", "192.0.2.1:1234")
	if code != 0 {
		t.Fatal(code)
	}
	a(5<<20, true)
	now = now.Add(51 * time.Second)
	b, code := start("B", "192.0.2.2:2345")
	if code != 0 {
		t.Fatal(code)
	}
	b(5<<20, false)
	if _, code = start("A", "192.0.2.1:1234"); code != 429 || tr.liveCount() != 1 {
		t.Fatalf("resume got %d, live=%d", code, tr.liveCount())
	}
	seek, code := start("B", "192.0.2.2:2346")
	if code != 0 {
		t.Fatalf("seek got %d", code)
	}
	seek(100, true)
	b(5<<20, true)
}

type stoppingSink struct {
	*httptest.ResponseRecorder
	afterFirstBlock func()
	reads           int
	bytes           int64
}

func (s *stoppingSink) ReadFrom(r io.Reader) (int64, error) {
	n, e := io.Copy(io.Discard, r)
	s.bytes += n
	s.reads++
	if s.reads == 2 {
		s.afterFirstBlock()
	}
	return n, e
}

func TestTerminateMidFileStopsReadFromAndWrite(t *testing.T) {
	tr := newPlaybackTracker("")
	v := requestViewer{Name: "test", Profile: "main"}
	k := playbackKey(v, "play/a")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, "GET", "/play/a", nil)
	info := playbackInfo{Title: "test", Kind: "movie", SizeBytes: 12 << 20}
	rep, code := tr.admit(k, v, info, r, 0, cancel)
	if code != 0 {
		t.Fatal(code)
	}
	sink := &stoppingSink{ResponseRecorder: httptest.NewRecorder()}
	rec := &statusRecorder{ResponseWriter: sink, started: time.Now()}
	w := &countingWriter{ResponseWriter: rec, ctx: ctx, report: rep, startedAt: time.Now(), onFirstByte: func(ms int64) {
		if sink.bytes != 1 || ms < 1 {
			t.Errorf("first byte measured after %d bytes", sink.bytes)
		}
	}}
	sink.afterFirstBlock = func() {
		ok, n := tr.terminate(k)
		if !ok || n != 1 || ctx.Err() == nil {
			t.Errorf("terminate=%v cancels=%d", ok, n)
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = f.Truncate(info.SizeBytes); err != nil {
		t.Fatal(err)
	}
	http.ServeContent(w, r, "a.mp4", time.Time{}, f)
	rep(w.sent, true)
	if w.sent != countingSendfileChunk+1 || rec.bytes != w.sent || sink.reads != 2 || tr.liveCount() != 0 {
		t.Fatalf("sent %d bytes, reads %d", w.sent, sink.reads)
	}
	if n, err := w.Write([]byte("more")); n != 0 || err != context.Canceled {
		t.Fatalf("write after stop: %d %v", n, err)
	}
	if _, code := tr.admit(k, v, info, r, 0, nil); code != 410 {
		t.Fatalf("reconnect: %d", code)
	}
}
