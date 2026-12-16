package stremio

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxLogMessageBytes = 4096

var logSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b((?:api[_-]?key|apikey|token|password|passwd|secret|authorization|x-plex-token|key)\s*[=:]\s*)("[^"]*"|\S+)`),
	regexp.MustCompile(`(?i)\b(bearer\s+)\S+`),
	regexp.MustCompile(`(//[^/\s:@]+:)[^/\s@]+@`),
	regexp.MustCompile(`\b[A-Za-z0-9_-]{32,}\b`),
}

var logUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// redactLogMessage removes credentials and long opaque tokens from an addon
// log line. Record ids stay so they can still be found in workflows.
func redactLogMessage(message string) string {
	message = logSecretPatterns[1].ReplaceAllString(message, "${1}…")
	message = logSecretPatterns[0].ReplaceAllString(message, "${1}…")
	message = logSecretPatterns[2].ReplaceAllString(message, "${1}…@")
	return logSecretPatterns[3].ReplaceAllStringFunc(message, func(token string) string {
		if logUUIDPattern.MatchString(token) {
			return token
		}
		return "…"
	})
}

// boundLogMessage keeps one log line below maxLogMessageBytes without
// splitting a UTF-8 rune.
func boundLogMessage(message string) string {
	if len(message) <= maxLogMessageBytes {
		return message
	}
	cut := maxLogMessageBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut] + "…"
}

// logf writes one addon log line through Media Manager's structured logger,
// tagged component=stremio. Lines about failures are warnings. Secrets are
// redacted and each line is length-bounded.
func logf(format string, args ...any) {
	message := boundLogMessage(redactLogMessage(fmt.Sprintf(format, args...)))
	lower := strings.ToLower(message)
	level := slog.LevelInfo
	for _, word := range []string{"error", "failed", "could not", "cannot", "unavailable", "panic", "timeout", "tidsgrænse"} {
		if strings.Contains(lower, word) {
			level = slog.LevelWarn
			break
		}
	}
	slog.Log(context.Background(), level, message, "component", "stremio")
}

const timeoutWarningInterval = time.Minute

var timeoutWarnings = struct {
	sync.Mutex
	last map[string]time.Time
}{last: map[string]time.Time{}}

// warnTimeout logs one short Danish warning for a dependency that missed its
// deadline. Each dependency is mentioned at most once a minute, so a stuck API
// cannot fill the log.
func warnTimeout(dependency string) {
	now := time.Now()
	timeoutWarnings.Lock()
	if timeoutWarnings.last == nil {
		timeoutWarnings.last = map[string]time.Time{}
	}
	if last, ok := timeoutWarnings.last[dependency]; ok && now.Sub(last) < timeoutWarningInterval {
		timeoutWarnings.Unlock()
		return
	}
	timeoutWarnings.last[dependency] = now
	timeoutWarnings.Unlock()
	logf("Tidsgrænse overskredet for %s – bruger cachede data", dependency)
}

// resetTimeoutWarnings clears the rate limiter; tests only.
func resetTimeoutWarnings() {
	timeoutWarnings.Lock()
	timeoutWarnings.last = map[string]time.Time{}
	timeoutWarnings.Unlock()
}
