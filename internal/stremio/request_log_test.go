package stremio

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlaybackLogsDescribeCompletedAndInterruptedTransfers(t *testing.T) {
	for _, tc := range []struct {
		name, method, body, result string
		cancel, writeError         bool
	}{
		{name: "complete range", method: "GET", body: "234", result: "complete"},
		{name: "short source", method: "GET", body: "2", result: "short"},
		{name: "client cancellation", method: "GET", body: "2", cancel: true, result: "client_closed"},
		{name: "write error", method: "GET", body: "234", writeError: true, result: "write_failed"},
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
			if tc.writeError {
				writer = failingResponseWriter{writer}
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

type failingResponseWriter struct{ http.ResponseWriter }

func (failingResponseWriter) Write([]byte) (int, error) { return 0, errors.New("test write failure") }
