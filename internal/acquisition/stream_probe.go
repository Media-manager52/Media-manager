package acquisition

import (
	"context"
	"sync"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
)

// ValidSourceProbePath accepts only a canonical path inside AltMount's mount.
func ValidSourceProbePath(path string) bool { return altmount.ValidStreamPath(path) }

type SourceProbeResult struct {
	Status    string    `json:"status"`
	Samples   int       `json:"samples"`
	CheckedAt time.Time `json:"checked_at"`
}
type probeRecord struct {
	result  SourceProbeResult
	expires time.Time
}
type streamProbeCache struct {
	mu      sync.Mutex
	records map[string]probeRecord
	active  int
}

// Probe is only called for a viewer-selected file. Cap both elapsed time and
// concurrency, and reuse recent samples instead of probing every seek.
func (p *StreamPreparer) Probe(ctx context.Context, path string) SourceProbeResult {
	result := SourceProbeResult{Status: "unavailable", CheckedAt: time.Now()}
	if !p.Configured() || !altmount.ValidStreamPath(path) {
		return result
	}
	p.probes.mu.Lock()
	if entry, ok := p.probes.records[path]; ok && time.Now().Before(entry.expires) {
		p.probes.mu.Unlock()
		return entry.result
	}
	p.probes.mu.Unlock()
	answer := p.flights.DoChan("probe:"+path, func() (any, error) {
		sampleResult := result
		p.probes.mu.Lock()
		if entry, ok := p.probes.records[path]; ok && time.Now().Before(entry.expires) {
			p.probes.mu.Unlock()
			return entry.result, nil
		}
		if p.probes.active >= 4 {
			p.probes.mu.Unlock()
			return sampleResult, nil
		}
		p.probes.active++
		p.probes.mu.Unlock()
		defer func() { p.probes.mu.Lock(); p.probes.active--; p.probes.mu.Unlock() }()
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		client, err := p.client(work)
		if err == nil {
			sample := client.Probe(work, path)
			sampleResult.Status, sampleResult.Samples = sample.Status, sample.Samples
		}
		ttl := 30 * time.Second
		if sampleResult.Status == "sampled" {
			ttl = 10 * time.Minute
		}
		p.probes.mu.Lock()
		if p.probes.records == nil || len(p.probes.records) >= 512 {
			p.probes.records = map[string]probeRecord{}
		}
		p.probes.records[path] = probeRecord{sampleResult, time.Now().Add(ttl)}
		p.probes.mu.Unlock()
		return sampleResult, nil
	})
	select {
	case <-ctx.Done():
		return result
	case value := <-answer:
		return value.Val.(SourceProbeResult)
	}
}
