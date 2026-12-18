package stremio

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Pre-measuring (kids profile only). Measuring when a list opens (measure.go)
// comes too late for the list a child sees first: preparing and reading a file
// takes seconds to a minute, and Nuvio does not fetch an open list again. So
// the kids profile goes through its films ahead of time and makes sure each
// has one upload that is prepared in AltMount and whose Danish speech was
// measured from the file itself (premeasure_pass.go orders the films: the
// first screen of the home rows first, then the rest of the rows and, with
// STREMIO_KIDS_PREMEASURE_SCOPE=catalog, every other film of the catalog):
//
//   - A film whose library file has a measured Danish track is covered.
//   - A list that already has a ready, measured Danish card (not Dolby Vision
//     without an HDR10 fallback) is covered.
//   - A measured Danish upload that is no longer ready is prepared again.
//   - Otherwise the most promising unmeasured upload is prepared, which makes
//     Media Manager measure it exactly as for a viewer. Promising: a Danish
//     original, a Danish voice track named by the name or the indexer, or a
//     NORDiC.ENG upload; after those, a Danish name tag (DANiSH, DAN.ENG).
//     1080p comes before 720p and 2160p, and a Dolby Vision name last. If its
//     file has no Danish speech, the next promising upload is tried, until
//     the film is covered or no promising upload is left.
//
// Searches, grabs and preparations go through Media Manager exactly as for a
// viewer, so every indexer's own limits, pauses and Media Manager's grab
// allowances apply. treasure-maps copies and season packs are never prepared
// (skipMeasuring). Each run writes a report with every film's outcome, the
// reason a film is still missing, and the preparations per indexer.
//
// A covered film is remembered with its prepared file: after a restart its
// card is still "ready" as long as the file is on the AltMount mount, not only
// for the 24 hours a viewer's preparation is kept.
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
