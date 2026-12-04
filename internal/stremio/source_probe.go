package stremio

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"
)

type sourceSample struct {
	Status    string    `json:"status"`
	Samples   int       `json:"samples"`
	CheckedAt time.Time `json:"checked_at"`
}
type sourceProbeEntry struct {
	result sourceSample
	until  time.Time
	done   chan struct{}
}
type playbackProbes struct {
	mu      sync.Mutex
	entries map[string]*sourceProbeEntry
	active  int
}

// Sample only a file the viewer actually plays. Seek requests share a sample;
// an unavailable check is diagnostic and never permanently hides the source.
func (a *addon) sampleSource(r *http.Request, raw string) {
	if !a.cfg.SourceProbe || r.Method == http.MethodHead || a.mm == nil {
		return
	}
	a.probes.mu.Lock()
	now := time.Now()
	if a.probes.entries == nil {
		a.probes.entries = map[string]*sourceProbeEntry{}
	}
	for path, entry := range a.probes.entries {
		select {
		case <-entry.done:
			if now.After(entry.until) {
				delete(a.probes.entries, path)
			}
		default:
		}
	}
	entry := a.probes.entries[raw]
	if entry == nil && len(a.probes.entries) < 512 && a.probes.active < 4 {
		entry = &sourceProbeEntry{done: make(chan struct{})}
		a.probes.entries[raw] = entry
		a.probes.active++
		a.probes.mu.Unlock()
		go func() {
			work, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4500*time.Millisecond)
			var result sourceSample
			err := a.mm.do(work, "POST", "/api/v1/streaming/probe", map[string]string{"path": raw}, &result)
			cancel()
			if err != nil {
				result = sourceSample{Status: "unavailable", CheckedAt: time.Now()}
			}
			ttl := 30 * time.Second
			if result.Status == "sampled" {
				ttl = 10 * time.Minute
			}
			a.probes.mu.Lock()
			entry.result, entry.until = result, time.Now().Add(ttl)
			a.probes.active--
			close(entry.done)
			a.probes.mu.Unlock()
			log.Printf("Playback source sample: status=%s ranges=%d", result.Status, result.Samples)
		}()
		return
	}
	a.probes.mu.Unlock()
}
