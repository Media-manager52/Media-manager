package stremio

import (
	"sync"
	"time"
)

// The Min side forms (problem reports, Min liste changes and TV choices) are
// cheap to call and easy to repeat. One token may post minSidePostLimit times
// per minSidePostWindow; after that the addon answers with a friendly Danish
// message until the window ends. In-memory on purpose: a restart forgets the
// counts, and nothing durable grows because of a noisy person.

const (
	// minSidePostLimit is how many form posts one token may send per window.
	minSidePostLimit = 20
	// minSidePostWindow is the accounting window for the Min side forms.
	minSidePostWindow = 10 * time.Minute
)

// minSideLimiter counts form posts per token in fixed windows. A refused post
// is not counted, so a person who keeps tapping cannot extend their own
// waiting time by accident.
type minSideLimiter struct {
	limit  int
	window time.Duration
	// now is time.Now; tests replace it to move time.
	now func() time.Time

	mu      sync.Mutex
	entries map[string]minSideEntry
}

// minSideEntry is one token's running window.
type minSideEntry struct {
	start time.Time
	count int
}

func newMinSideLimiter() *minSideLimiter {
	return &minSideLimiter{
		limit:   minSidePostLimit,
		window:  minSidePostWindow,
		now:     time.Now,
		entries: map[string]minSideEntry{},
	}
}

// allow reports whether key may post now, and counts the post when it may.
// A nil limiter allows everything so a partially wired addon keeps working.
func (limiter *minSideLimiter) allow(key string) bool {
	if limiter == nil {
		return true
	}
	now := limiter.now()
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	limiter.pruneLocked(now)
	entry := limiter.entries[key]
	if entry.start.IsZero() || now.Sub(entry.start) >= limiter.window {
		limiter.entries[key] = minSideEntry{start: now, count: 1}
		return true
	}
	if entry.count >= limiter.limit {
		return false
	}
	entry.count++
	limiter.entries[key] = entry
	return true
}

// pruneLocked forgets windows that have ended, so a token that stops posting
// does not stay in memory.
func (limiter *minSideLimiter) pruneLocked(now time.Time) {
	for key, entry := range limiter.entries {
		if now.Sub(entry.start) >= limiter.window {
			delete(limiter.entries, key)
		}
	}
}
