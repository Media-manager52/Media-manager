// Package ops gives the owner a view of the running server: the latest log
// lines (with secrets hidden) and host resource use.
package ops

import (
	"bytes"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

// LogEntry is one log line kept for the website.
type LogEntry struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Message string    `json:"message"`
}

// LogRing keeps the newest log lines in memory. It never writes to disk.
type LogRing struct {
	mu      sync.Mutex
	entries []LogEntry
	next    int
	full    bool
}

// NewLogRing keeps up to size lines.
func NewLogRing(size int) *LogRing {
	if size <= 0 {
		size = 1000
	}
	return &LogRing{entries: make([]LogEntry, size)}
}

func (ring *LogRing) add(entry LogEntry) {
	ring.mu.Lock()
	defer ring.mu.Unlock()
	ring.entries[ring.next] = entry
	ring.next = (ring.next + 1) % len(ring.entries)
	if ring.next == 0 {
		ring.full = true
	}
}

// Recent returns up to limit lines, newest first, at or above minLevel and
// containing needle (case-insensitive) when given.
func (ring *LogRing) Recent(limit int, minLevel slog.Level, needle string) []LogEntry {
	ring.mu.Lock()
	defer ring.mu.Unlock()
	count := ring.next
	if ring.full {
		count = len(ring.entries)
	}
	needle = strings.ToLower(strings.TrimSpace(needle))
	out := []LogEntry{}
	for i := 0; i < count && len(out) < limit; i++ {
		entry := ring.entries[(ring.next-1-i+len(ring.entries))%len(ring.entries)]
		if levelOf(entry.Level) < minLevel {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(entry.Message), needle) {
			continue
		}
		out = append(out, entry)
	}
	return out
}

func levelOf(name string) slog.Level {
	var level slog.Level
	if level.UnmarshalText([]byte(name)) != nil {
		return slog.LevelInfo
	}
	return level
}

var secretPatterns = []*regexp.Regexp{
	// key=value and key: value pairs whose name says secret.
	regexp.MustCompile(`(?i)\b((?:api[_-]?key|apikey|token|password|passwd|secret|authorization|x-plex-token|key)\s*[=:]\s*)("[^"]*"|\S+)`),
	regexp.MustCompile(`(?i)\b(bearer\s+)\S+`),
	// URL user:password@host
	regexp.MustCompile(`(//[^/\s:@]+:)[^/\s@]+@`),
	// Long opaque tokens such as personal addon addresses.
	regexp.MustCompile(`\b[A-Za-z0-9_-]{32,}\b`),
}

// Redact hides credentials and long tokens in a log line.
func Redact(line string) string {
	line = secretPatterns[1].ReplaceAllString(line, "${1}…")
	line = secretPatterns[0].ReplaceAllString(line, "${1}…")
	line = secretPatterns[2].ReplaceAllString(line, "${1}…@")
	return secretPatterns[3].ReplaceAllStringFunc(line, func(token string) string {
		if uuidPattern.MatchString(token) {
			return token // record ids help find a workflow; they are not secrets
		}
		return "…"
	})
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Writer returns an io.Writer that adds each "2006/01/02 15:04:05 LEVEL msg"
// line (the standard log and slog default format) to the ring, redacted.
// Use it with log.SetOutput(io.MultiWriter(os.Stderr, ring.Writer())) so the
// console output stays exactly as before.
func (ring *LogRing) Writer() *RingWriter { return &RingWriter{ring: ring} }

// RingWriter feeds log output into a LogRing line by line.
type RingWriter struct {
	ring    *LogRing
	mu      sync.Mutex
	pending []byte
}

func (w *RingWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.pending = append(w.pending, data...)
	for {
		end := bytes.IndexByte(w.pending, '\n')
		if end < 0 {
			break
		}
		w.ring.add(parseLogLine(string(w.pending[:end])))
		w.pending = w.pending[end+1:]
	}
	if len(w.pending) > 64<<10 { // a runaway line without newline
		w.ring.add(parseLogLine(string(w.pending)))
		w.pending = nil
	}
	return len(data), nil
}

func parseLogLine(line string) LogEntry {
	entry := LogEntry{Time: time.Now().UTC(), Level: "INFO", Message: line}
	parts := strings.SplitN(line, " ", 4)
	if len(parts) >= 3 {
		if at, err := time.ParseInLocation("2006/01/02 15:04:05", parts[0]+" "+parts[1], time.Local); err == nil {
			entry.Time = at.UTC()
			rest := strings.Join(parts[2:], " ")
			switch parts[2] {
			case "DEBUG", "INFO", "WARN", "ERROR":
				entry.Level = parts[2]
				rest = ""
				if len(parts) == 4 {
					rest = parts[3]
				}
			}
			entry.Message = rest
		}
	}
	entry.Message = Redact(entry.Message)
	return entry
}
