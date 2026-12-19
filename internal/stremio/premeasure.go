package stremio

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// The night job prepares titles before the viewer opens a list. Personal
// titles and the next episode have priority, followed by the first screen,
// the remaining home rows and (optionally) the catalogue.
//
// Main needs a usable library file or healthy prepared upload. Kids need
// measured Danish programme audio and a compatible picture. Try to restore
// a missing measured file first, then rank available hints using prior
// outcomes. Explore can take one turn even after a disproved audio hint.
// No whole-series packs or treasure-maps copies are prepared for measuring.
//
// Each profile remembers ready files across restarts. The kids night budget
// survives restarts too. A missing file must be prepared again before it
// counts toward coverage.
const (
	premeasureDefaultDepth = 8
	premeasureDir          = "premeasure"
	firstListsMaxBytes     = 2 << 20
	// premeasureForget drops a covered film whose file has been gone from
	// the mount this long.
	premeasureForget = 90 * 24 * time.Hour
	// A film checked outside the first screen is checked again after
	// premeasureRecheck, or after premeasureRecheckLimited when an indexer
	// had reached its limit or did not answer (its uploads were missing).
	premeasureRecheck        = 7 * 24 * time.Hour
	premeasureRecheckLimited = 20 * time.Hour
	// premeasureFirstScreenRecheck: a covered first-screen film checked
	// this recently is not searched again when the addon restarts.
	premeasureFirstScreenRecheck = 12 * time.Hour
)

var (
	// premeasureMeasureWait bounds the wait for Media Manager's measurement
	// of a prepared upload (it gives up reading after 90 seconds).
	premeasureMeasureWait atomic.Int64
	premeasurePoll        atomic.Int64
	// premeasureIncompleteWait is how long a search that left a slow
	// provider (OldBoys) loading is given before it is asked again; Media
	// Manager keeps such a list for 30 seconds.
	premeasureIncompleteWait = 35 * time.Second
	// premeasureVisibleWait is how long a just-prepared file may take to
	// appear on the AltMount mount.
	premeasureVisibleWait = 10 * time.Second
	// premeasureSearchGap spaces consecutive background pre-measure searches
	// across profiles just past the 3 s Newznab pacing floor AFTER an uncached
	// search finishes, so parallel night workers (including 4 s two-step series
	// searches) do not collide into the 2.5 s browse soft deadline and stall
	// for premeasureIncompleteWait. Live viewer searches never use this gate.
	premeasureSearchGap    = 3200 * time.Millisecond
	premeasureCacheSkip    = 50 * time.Millisecond
	premeasureSearchSlot   = make(chan struct{}, 1)
	premeasureSearchGateMu sync.Mutex
	premeasureNextSearchAt time.Time
)

func init() {
	premeasureMeasureWait.Store(int64(100 * time.Second))
	premeasurePoll.Store(int64(4 * time.Second))
}

func premeasureMeasureWaitDuration() time.Duration {
	return time.Duration(premeasureMeasureWait.Load())
}
func premeasurePollDuration() time.Duration { return time.Duration(premeasurePoll.Load()) }

func setPremeasureSearchGap(gap time.Duration) func() {
	premeasureSearchGateMu.Lock()
	prevGap := premeasureSearchGap
	premeasureSearchGap = gap
	premeasureNextSearchAt = time.Time{}
	premeasureSearchGateMu.Unlock()
	return func() {
		premeasureSearchGateMu.Lock()
		premeasureSearchGap = prevGap
		premeasureNextSearchAt = time.Time{}
		premeasureSearchGateMu.Unlock()
	}
}

func runPacedPremeasureSearch(ctx context.Context, fn func() ([]streamEntry, bool, error)) ([]streamEntry, error) {
	premeasureSearchGateMu.Lock()
	gap := premeasureSearchGap
	premeasureSearchGateMu.Unlock()
	if gap <= 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries, _, err := fn()
		return entries, err
	}
	select {
	case premeasureSearchSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-premeasureSearchSlot }()

	premeasureSearchGateMu.Lock()
	gap = premeasureSearchGap
	wait := time.Until(premeasureNextSearchAt)
	premeasureSearchGateMu.Unlock()
	if gap > 0 && wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	started := time.Now()
	entries, incomplete, err := fn()
	if gap > 0 && time.Since(started) >= premeasureCacheSkip {
		// When providers miss the browse deadline they keep running in the
		// background; give them an extra pacing window before the next worker
		// starts so late completions do not collide with the next search.
		cooldown := gap
		if incomplete {
			cooldown *= 2
		}
		premeasureSearchGateMu.Lock()
		premeasureNextSearchAt = time.Now().Add(cooldown)
		premeasureSearchGateMu.Unlock()
	}
	return entries, err
}
