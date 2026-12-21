package stremio

import (
	"context"
	"sync/atomic"
	"time"
)

// StreamSample contains no credential, file path or viewing identity. Each
// NZB contributes at most once. Missing labels do not imply negative audio.
type StreamSample struct {
	Title, Indexer, ID              string
	Year, Season                    int
	Claim                           []string
	Readable, Known, Danish, DVOnly bool
}

type streamSampleBackend interface {
	StreamSamples(context.Context) ([]StreamSample, error)
}

type streamLearning struct {
	model     atomic.Pointer[streamModel]
	refreshAt atomic.Int64
	loading   atomic.Bool
}

type streamModel struct {
	rates     map[string]streamRate
	precision map[string]streamRate
	explore   streamRate
	samples   int
}

type streamRate struct{ N, Hits int }

func (r streamRate) add(success bool) streamRate {
	r.N++
	if success {
		r.Hits++
	}
	return r
}

// Blend sparse observations toward the broader estimate. The same upload
// may match several features, so combine estimates by averaging, never by
// counting the matched samples as independent votes.
func (r streamRate) estimate(base, strength int) int {
	return (100*r.Hits + base*strength + (r.N+strength)/2) / (r.N + strength)
}

func trainStreams(snapshot *catalogSnapshot, rows []StreamSample) *streamModel {
	m := &streamModel{rates: map[string]streamRate{}, precision: map[string]streamRate{}, samples: len(rows)}
	for _, row := range rows {
		item, found := snapshot.Lookup(row.ID)
		// When training with a real profile snapshot (such as kids), a title
		// outside that snapshot has an unknown original language — an adult
		// Danish film must not teach the kids model that untagged releases
		// carry Danish dubs.
		unknownTitle := snapshot != nil && row.ID != "" && !found
		f := streamFeatures(row, item)
		for _, key := range f.keys {
			m.rates["read/"+key] = m.rates["read/"+key].add(row.Readable)
			if row.Readable {
				m.rates["tv/"+key] = m.rates["tv/"+key].add(!row.DVOnly)
				if row.Known && !(unknownTitle && f.untagged) {
					m.rates[key] = m.rates[key].add(row.Danish)
				}
			}
		}
		if row.Readable && row.Known && hasDanish(row.Claim) {
			m.precision[row.Indexer] = m.precision[row.Indexer].add(row.Danish)
		}
		if f.explorable && !unknownTitle && (!row.Readable || row.Known) {
			m.explore = m.explore.add(row.Readable && row.Danish && !row.DVOnly)
		}
	}
	return m
}

// Never block the interactive viewer on training. A failed refresh retains
// the last complete model. Night workers warm it before selecting a title.
func (u *usenetService) refreshLearning(ctx context.Context, wait bool) {
	if u.a == nil {
		return
	}
	backend, ok := u.a.insights.(streamSampleBackend)
	if !ok || time.Now().Unix() < u.learning.refreshAt.Load() || !u.learning.loading.CompareAndSwap(false, true) {
		return
	}
	refresh := func() {
		defer u.learning.loading.Store(false)
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		samples, err := backend.StreamSamples(work)
		if err != nil {
			u.learning.refreshAt.Store(time.Now().Add(time.Minute).Unix())
			return
		}
		u.learning.model.Store(trainStreams(u.a.currentSnapshot(), samples))
		u.learning.refreshAt.Store(time.Now().Add(15 * time.Minute).Unix())
	}
	if wait {
		refresh()
	} else {
		go refresh()
	}
}

// Preserve a discovery floor even when the previous sample was unlucky.
// Only substantial evidence changes the old 40-choice ceiling.
func (u *usenetService) exploreAllowance() int {
	m := u.learning.model.Load()
	if m == nil || m.explore.N < 20 {
		return premeasureExplorePerRun
	}
	return min(premeasureExplorePerRun, max(8, m.explore.estimate(24, 20)*2))
}
