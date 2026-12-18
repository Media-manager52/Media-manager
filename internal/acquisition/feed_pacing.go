package acquisition

import (
	"time"

	"github.com/media-manager/media-manager/internal/indexers"
)

// feedStreamInterval is the saved read interval within its bounds. The lower
// bound keeps the reads, with every page they may take, inside their share of
// the indexer's query allowance; a read with several requests (streams) has a
// floor that many times longer.
func feedStreamInterval(saved time.Duration, budget indexers.Budget, streams int) time.Duration {
	if streams < 1 {
		streams = 1
	}
	interval := saved
	if interval <= 0 {
		interval = feedStartInterval
	}
	floor := feedMinInterval
	if budget.QueryLimit > 0 && budget.LimitWindow > 0 {
		// A read may take feedMaxPages requests, so every read is counted as
		// that many against the share.
		byBudget := budget.LimitWindow * feedBudgetPages * feedBudgetShare * time.Duration(streams) / time.Duration(budget.QueryLimit)
		if byBudget > floor {
			floor = byBudget
		}
	}
	if interval > feedMaxInterval {
		interval = feedMaxInterval
	}
	if interval < floor {
		interval = floor
	}
	return interval
}

// nextFeedStreamInterval follows the indexer's upload rate: read sooner when
// most of the first page is new, later when little of it is.
func nextFeedStreamInterval(current time.Duration, fresh, pageSize int, firstRead bool, budget indexers.Budget, streams int) time.Duration {
	next := current
	switch {
	case firstRead || pageSize == 0:
	case fresh*10 >= pageSize*6:
		next = current * 2 / 3
	case fresh*10 < pageSize*2:
		next = current * 3 / 2
	}
	return feedStreamInterval(next, budget, streams)
}

func feedFailureDelay(consecutive int) time.Duration {
	delay := feedFailureBackoff
	for i := 1; i < consecutive && delay < feedFailureCap; i++ {
		delay *= 2
	}
	if delay > feedFailureCap {
		delay = feedFailureCap
	}
	return delay
}

// feedSeen remembers the newest upload IDs of one indexer, oldest forgotten
// first. It lives in memory: after a restart everything on the first page is
// new once, and matches already saved are not saved again.
type feedSeen struct {
	known map[string]bool
	order []string
}

func (seen *feedSeen) empty() bool { return len(seen.known) == 0 }

// newest returns at most limit of the most recently added IDs, oldest first.
func (seen *feedSeen) newest(limit int) []string {
	start := 0
	if len(seen.order) > limit {
		start = len(seen.order) - limit
	}
	return append([]string(nil), seen.order[start:]...)
}

// add reports whether id was new.
func (seen *feedSeen) add(id string) bool {
	if seen.known[id] {
		return false
	}
	seen.known[id] = true
	seen.order = append(seen.order, id)
	if len(seen.order) > feedSeenLimit {
		drop := len(seen.order) - feedSeenLimit
		for _, old := range seen.order[:drop] {
			delete(seen.known, old)
		}
		seen.order = append([]string(nil), seen.order[drop:]...)
	}
	return true
}
