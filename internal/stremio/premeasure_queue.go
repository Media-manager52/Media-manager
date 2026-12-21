package stremio

import (
	"context"
	"sync"
	"time"
)

// A short window keeps the next chance close to the first, without keeping
// thousands of search results alive or letting retries starve other titles.
const premeasureWindow = 8
const premeasurePending = "pending_next_turn"

func (a *addon) premeasureRun(ctx context.Context, films []premeasureFilm, indexes []int, until time.Time, done func(int, premeasureResult)) {
	if !a.cfg.KidsMode {
		a.premeasureRound(ctx, films, indexes, until, nil, done)
		return
	}
	for len(indexes) > 0 {
		n := 1
		for n < len(indexes) && n < premeasureWindow && films[indexes[n]].Phase == films[indexes[0]].Phase {
			n++
		}
		window := indexes[:n]
		indexes = indexes[n:]
		var previous map[int][]premeasureAttempt
		for len(window) > 0 {
			var mu sync.Mutex
			results := map[int]premeasureResult{}
			complete := a.premeasureRound(ctx, films, window, until, previous, func(i int, result premeasureResult) {
				mu.Lock()
				results[i] = result
				mu.Unlock()
				if result.Outcome != premeasurePending {
					done(i, result)
				}
			})
			var next []int
			pending := map[int][]premeasureAttempt{}
			for _, i := range window {
				result, ok := results[i]
				if ok && result.Outcome != premeasurePending {
					continue
				}
				if !ok {
					result = premeasureResultFor(films[i])
					result.Attempts = previous[i]
				}
				if len(result.Attempts) == 0 {
					continue
				}
				if !complete {
					result.Outcome, result.Limited, result.Reason = premeasureMissing, true, "Næste forsøg blev udsat, fordi kørslen stoppede"
					a.usenet.recordSelection(films[i], nil, result)
					done(i, result)
					continue
				}
				next = append(next, i)
				pending[i] = result.Attempts
			}
			if !complete {
				if ctx.Err() == nil && a.playbackShieldActive() {
					for _, remaining := range indexes {
						result := premeasureResultFor(films[remaining])
						result.Outcome, result.Reason, result.Limited = premeasureMissing, premeasureShieldDeferredReason, true
						done(remaining, result)
					}
				}
				return
			}
			window, previous = next, pending
		}
	}
}
