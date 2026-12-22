package stremio

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func TestPlaybackLogsDescribeCompletedAndInterruptedTransfers(t *testing.T) {
	for _, tc := range []struct {
		name, method, body, result string
		cancel                     bool
		writeError                 error
	}{
		{name: "complete range", method: "GET", body: "234", result: "complete"},
		{name: "short source", method: "GET", body: "2", result: "short"},
		{name: "client cancellation", method: "GET", body: "2", cancel: true, result: "client_closed"},
		{name: "write error", method: "GET", body: "234", writeError: errors.New("test write failure"), result: "write_failed"},
		{name: "player closed first", method: "GET", body: "234", writeError: &net.OpError{Op: "write", Err: os.NewSyscallError("write", syscall.ECONNRESET)}, result: "client_closed"},
		{name: "head", method: "HEAD", result: "no_body"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			defer log.SetOutput(previous)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			handler := logProfileRequests(func() []string { return []string{testToken} }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "3")
				w.Header().Set("Content-Range", "bytes 2-4/10")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write([]byte(tc.body))
				if tc.cancel {
					cancel()
				}
			}))
			var writer http.ResponseWriter = httptest.NewRecorder()
			if tc.writeError != nil {
				writer = failingResponseWriter{writer, tc.writeError}
			}
			r := httptest.NewRequest(tc.method, "/"+testToken+"/usenet/"+choiceID+"?secret=do-not-log", nil).WithContext(ctx)
			handler.ServeHTTP(writer, r)
			got := output.String()
			if !strings.Contains(got, "transfer="+tc.result) || !strings.Contains(got, "expected=3") || !strings.Contains(got, `content_range="bytes 2-4/10"`) {
				t.Fatalf("wrong transfer diagnostics: %s", got)
			}
			if strings.Contains(got, testToken) || strings.Contains(got, "do-not-log") {
				t.Fatal("request secrets leaked into diagnostics")
			}
		})
	}
}

type failingResponseWriter struct {
	http.ResponseWriter
	err error
}

func (writer failingResponseWriter) Write([]byte) (int, error) { return 0, writer.err }

func TestRequestLogsHideTokensAndAPIKeys(t *testing.T) {
	output := captureLogs(t)
	apiKey := "sk-live-api-key-0123456789abcdefghijkl"
	handler := logProfileRequests(func() []string { return []string{testToken, apiKey, ""} }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/"+testToken+"/"+apiKey+"/rest?apikey=query-secret-key&token=query-secret-token", nil))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	got := output.String()
	for _, secret := range []string{testToken, apiKey, "query-secret-key", "query-secret-token"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q leaked into request logs:\n%s", secret, got)
		}
	}
	if !strings.Contains(got, "GET /<token>/<token>/rest 204") {
		t.Fatalf("request line missing redacted path or status: %s", got)
	}
	if strings.Contains(got, "/healthz") {
		t.Fatalf("health check was logged: %s", got)
	}
}

func TestRequestLogsStayBoundedInSize(t *testing.T) {
	output := captureLogs(t)
	handler := logProfileRequests(func() []string { return []string{testToken} }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("BODY-" + strings.Repeat("x", 1<<20)))
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/"+testToken+"/"+strings.Repeat("word/", 5000), nil))
	got := strings.TrimSpace(output.String())
	if lines := strings.Split(got, "\n"); len(lines) != 1 {
		t.Fatalf("got %d request log lines, want 1", len(lines))
	}
	if len(got) > maxLogMessageBytes+256 || strings.Contains(got, "BODY-") {
		t.Fatalf("request log line is not bounded or contains the body (%d bytes)", len(got))
	}
}

func TestRequestLogsConcurrentWritesAreRaceFree(t *testing.T) {
	output := captureLogs(t)
	handler := logProfileRequests(func() []string { return []string{testToken} }, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	const requests = 40
	var wg sync.WaitGroup
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/"+testToken+"/stream/movie/tt"+strconv.Itoa(i)+"?apikey=concurrent-secret", nil))
		}(i)
	}
	wg.Wait()
	got := output.String()
	if strings.Contains(got, testToken) || strings.Contains(got, "concurrent-secret") {
		t.Fatalf("secret leaked under concurrent requests:\n%s", got)
	}
	if lines := strings.Split(strings.TrimSpace(got), "\n"); len(lines) != requests {
		t.Fatalf("got %d request log lines, want %d", len(lines), requests)
	}
}
