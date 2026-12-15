package relay

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestAHeadRequestReturnsTheHeadersWithoutABody(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	front, _ := relayFor(t, up)
	response, err := http.Head(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if got := response.Header.Get("Accept-Ranges"); got != "bytes" {
		t.Fatalf("Accept-Ranges = %q, want bytes", got)
	}
	if response.ContentLength != int64(len(video)) {
		t.Fatalf("Content-Length = %d, want %d", response.ContentLength, len(video))
	}
	if want := up.modified.UTC().Format(http.TimeFormat); response.Header.Get("Last-Modified") != want {
		t.Fatalf("Last-Modified = %q, want %q", response.Header.Get("Last-Modified"), want)
	}
	if len(body) != 0 {
		t.Fatalf("body has %d bytes, want none", len(body))
	}
}

func TestASuffixRangeIsForwarded(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	front, _ := relayFor(t, up)
	request, _ := http.NewRequest(http.MethodGet, front.URL+"/tok/usenet/abc", nil)
	request.Header.Set("Range", "bytes=-500")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := up.ranges.Load(int32(1)); got != "bytes=-500" {
		t.Fatalf("upstream Range = %v, want bytes=-500", got)
	}
	want := video[len(video)-500:]
	if response.StatusCode != http.StatusPartialContent || !bytes.Equal(body, want) {
		t.Fatalf("status %d, %d bytes, want 206 with the last 500 bytes", response.StatusCode, len(body))
	}
	wantRange := "bytes " + strconv.Itoa(len(video)-500) + "-" + strconv.Itoa(len(video)-1) + "/" + strconv.Itoa(len(video))
	if got := response.Header.Get("Content-Range"); got != wantRange {
		t.Fatalf("Content-Range = %q, want %q", got, wantRange)
	}
}

func TestAnOpenEndedRangeIsForwarded(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	front, _ := relayFor(t, up)
	request, _ := http.NewRequest(http.MethodGet, front.URL+"/tok/usenet/abc", nil)
	request.Header.Set("Range", "bytes=100-")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := up.ranges.Load(int32(1)); got != "bytes=100-" {
		t.Fatalf("upstream Range = %v, want bytes=100-", got)
	}
	if response.StatusCode != http.StatusPartialContent || !bytes.Equal(body, video[100:]) {
		t.Fatalf("status %d, %d bytes, want 206 from byte 100 to the end", response.StatusCode, len(body))
	}
	wantRange := "bytes 100-" + strconv.Itoa(len(video)-1) + "/" + strconv.Itoa(len(video))
	if got := response.Header.Get("Content-Range"); got != wantRange {
		t.Fatalf("Content-Range = %q, want %q", got, wantRange)
	}
}

func TestAnInvalidRangeIsPassedThrough(t *testing.T) {
	up := &upstream{modified: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), content: video}
	front, backend := relayFor(t, up)
	ask := func(base string) (*http.Response, []byte) {
		request, _ := http.NewRequest(http.MethodGet, base+"/tok/usenet/abc", nil)
		request.Header.Set("Range", "bytes=999999999-")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response, body
	}
	direct, directBody := ask(backend.URL)
	viaRelay, relayBody := ask(front.URL)
	if direct.StatusCode != http.StatusRequestedRangeNotSatisfiable || viaRelay.StatusCode != direct.StatusCode {
		t.Fatalf("status via relay = %d, direct = %d, want 416", viaRelay.StatusCode, direct.StatusCode)
	}
	if viaRelay.Header.Get("Content-Range") != direct.Header.Get("Content-Range") {
		t.Fatalf("Content-Range via relay = %q, direct = %q", viaRelay.Header.Get("Content-Range"), direct.Header.Get("Content-Range"))
	}
	if !bytes.Equal(relayBody, directBody) {
		t.Fatalf("body via relay = %q, direct = %q", relayBody, directBody)
	}
}

func TestAClientThatDisconnectsMidStreamLeavesNoGoroutinesBehind(t *testing.T) {
	handlerDone := make(chan struct{})
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.Itoa(len(video)))
		w.WriteHeader(http.StatusOK)
		flusher := w.(http.Flusher)
		for offset := 0; offset < len(video); offset += 64 << 10 {
			end := offset + 64<<10
			if end > len(video) {
				end = len(video)
			}
			if _, err := w.Write(video[offset:end]); err != nil {
				return
			}
			flusher.Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	})
	front, _ := relayFor(t, slow)
	runtime.GC()
	before := runtime.NumGoroutine()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	defer client.CloseIdleConnections()
	response, err := client.Get(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(response.Body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	response.Body.Close() // the viewer closes the player
	select {
	case <-handlerDone:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream handler is still running after the viewer left")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && runtime.NumGoroutine() > before {
		time.Sleep(20 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines after disconnect = %d, want at most %d", after, before)
	}
}

func TestAResumeAnsweredWithTwoHundredStopsTheStream(t *testing.T) {
	const cut = 1 << 20
	full := video
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(full)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(full[:cut])
			w.(http.Flusher).Flush()
			conn, _, _ := http.NewResponseController(w).Hijack()
			_ = conn.Close()
			return
		}
		// Wrong: answers the Range request with the whole file as 200 again.
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.Itoa(len(full)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(full)
	})
	front, _ := relayFor(t, handler)
	response, err := http.Get(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got, _ := io.ReadAll(response.Body)
	if len(got) != cut {
		t.Fatalf("got %d bytes, want the stream to stop at the cut (%d)", len(got), cut)
	}
	if calls.Load() < 2 {
		t.Fatalf("resume was not attempted (calls = %d)", calls.Load())
	}
}

func TestAChangedEtagAfterAResumeStopsTheStream(t *testing.T) {
	const cut = 1 << 20
	full := video
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		w.Header().Set("Accept-Ranges", "bytes")
		if call == 1 {
			w.Header().Set("ETag", `"before"`)
			w.Header().Set("Content-Length", strconv.Itoa(len(full)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(full[:cut])
			w.(http.Flusher).Flush()
			conn, _, _ := http.NewResponseController(w).Hijack()
			_ = conn.Close()
			return
		}
		w.Header().Set("ETag", `"after"`)
		w.Header().Set("Content-Range", "bytes "+strconv.Itoa(cut)+"-"+strconv.Itoa(len(full)-1)+"/"+strconv.Itoa(len(full)))
		w.Header().Set("Content-Length", strconv.Itoa(len(full)-cut))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(full[cut:])
	})
	front, _ := relayFor(t, handler)
	response, err := http.Get(front.URL + "/tok/usenet/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	got, _ := io.ReadAll(response.Body)
	if len(got) != cut {
		t.Fatalf("got %d bytes, want the stream to stop at the cut (%d)", len(got), cut)
	}
	if calls.Load() < 2 {
		t.Fatalf("resume was not attempted (calls = %d)", calls.Load())
	}
}

func TestParseSpanReadsOffsetsAboveFourGiB(t *testing.T) {
	response := &http.Response{
		StatusCode: http.StatusPartialContent,
		Header:     http.Header{"Content-Range": {"bytes 5368709120-5368713215/10737418240"}},
	}
	got, ok := parseSpan(response)
	if !ok {
		t.Fatal("parseSpan rejected a 206 above 4 GiB")
	}
	want := span{start: 5368709120, end: 5368713215, total: 10737418240}
	if got != want {
		t.Fatalf("span = %+v, want %+v", got, want)
	}
}

func TestAnExpiredWindowAnswersBadGateway(t *testing.T) {
	var calls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "down", http.StatusBadGateway)
	}))
	t.Cleanup(backend.Close)
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := New(target)
	proxy.Window = 150 * time.Millisecond
	proxy.retryEvery = 20 * time.Millisecond
	front := httptest.NewServer(proxy)
	t.Cleanup(front.Close)
	response, err := http.Get(front.URL + "/tok/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body %q)", response.StatusCode, body)
	}
	if calls.Load() < 2 {
		t.Fatalf("upstream calls = %d, want retries before giving up", calls.Load())
	}
}
