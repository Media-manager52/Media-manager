package stremio

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func captureLogs(t *testing.T) *lockedBuffer {
	t.Helper()
	output := &lockedBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(output, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return output
}

func TestLogfRedactsTokensAndAPIKeysAndMarksFailures(t *testing.T) {
	output := captureLogs(t)
	apiKey := "mdblist-api-key-secret-0123456789abcdef"
	token := testToken
	logf("catalog refresh failed with apikey=%s token: %q Authorization=Bearer short-secret https://user:pw@example.test/x", apiKey, token)
	logf("catalog refresh completed")
	got := output.String()
	for _, secret := range []string{apiKey, token, "short-secret", "pw@"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q leaked into logs:\n%s", secret, got)
		}
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2:\n%s", len(lines), got)
	}
	if !strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], "component=stremio") {
		t.Fatalf("failure line is not a tagged warning: %s", lines[0])
	}
	if !strings.Contains(lines[1], "level=INFO") || !strings.Contains(lines[1], "component=stremio") {
		t.Fatalf("success line is not a tagged info line: %s", lines[1])
	}
}

func TestLogfKeepsLinesBoundedInSize(t *testing.T) {
	output := captureLogs(t)
	logf("%s", strings.Repeat("word ", 5000))
	logf("%s", strings.Repeat("æ", maxLogMessageBytes))
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want 2", len(lines))
	}
	for _, line := range lines {
		if len(line) > maxLogMessageBytes+256 {
			t.Fatalf("log line grew to %d bytes", len(line))
		}
		if !utf8.ValidString(line) {
			t.Fatal("truncated log line is not valid UTF-8")
		}
	}
}

func TestLogfConcurrentWritesAreRaceFree(t *testing.T) {
	output := captureLogs(t)
	const workers, perWorker = 16, 25
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				logf("worker %d request failed apikey=secret-%d-%d", worker, worker, i)
			}
		}(worker)
	}
	wg.Wait()
	got := output.String()
	if strings.Contains(got, "secret-") {
		t.Fatalf("API key leaked under concurrent logging:\n%s", got)
	}
	if lines := strings.Split(strings.TrimSpace(got), "\n"); len(lines) != workers*perWorker {
		t.Fatalf("got %d log lines, want %d", len(lines), workers*perWorker)
	}
}
