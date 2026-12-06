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
type SourceHealthResult struct {
	Status    string    `json:"status"`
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
type healthRecord struct {
	result  SourceHealthResult
	expires time.Time
}
type streamHealthCache struct {
	mu      sync.Mutex
	records map[string]healthRecord
}

// FileHealth reads AltMount's recorded health status for a prepared stream
// file ("healthy", "degraded", "corrupted", or "unknown"). Results are cached
// briefly (10s) so newly degraded files are spotted right away and repaired
// files become playable again once AltMount flips them back to healthy.
func (p *StreamPreparer) FileHealth(ctx context.Context, path string) SourceHealthResult {
	result := SourceHealthResult{Status: "unknown", CheckedAt: time.Now()}
	if !p.Configured() || !altmount.ValidStreamPath(path) {
		return result
	}
	p.health.mu.Lock()
	if entry, ok := p.health.records[path]; ok && time.Now().Before(entry.expires) {
		p.health.mu.Unlock()
		return entry.result
	}
	p.health.mu.Unlock()
	answer := p.flights.DoChan("health:"+path, func() (any, error) {
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		current := SourceHealthResult{Status: "unknown", CheckedAt: time.Now()}
		client, err := p.client(work)
		if err == nil {
			if status, statusErr := client.FileHealthStatus(work, path); statusErr == nil && status != "" {
				current.Status = status
			}
		}
		p.health.mu.Lock()
		if p.health.records == nil || len(p.health.records) >= 512 {
			p.health.records = map[string]healthRecord{}
		}
		p.health.records[path] = healthRecord{result: current, expires: time.Now().Add(10 * time.Second)}
		p.health.mu.Unlock()
		return current, nil
	})
	select {
	case <-ctx.Done():
		return result
	case value := <-answer:
		return value.Val.(SourceHealthResult)
	}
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
