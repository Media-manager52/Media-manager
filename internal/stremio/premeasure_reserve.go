package stremio

import (
	"context"
	"math"
	"sync"
	"time"
)

// Pre-measuring leaves a reserve of every indexer's daily grabs and queries
// for viewers: it never prepares a copy from an indexer with less than a
// quarter of its grabs left (another indexer's copy of the same release is
// used instead), and it pauses while an indexer has less than a quarter of
// its queries left (a search asks every indexer). Media Manager's own limits
// and pauses still apply on top. Without the budgets (an older Media
// Manager, an error) it goes on as before.
const (
	premeasureReserveShare = 4 // 1/4 of each limit stays for viewers
	premeasureBudgetTTL    = 2 * time.Minute
)

var premeasureReservePause = 15 * time.Minute

// indexerBudget is one indexer's rolling-window budget
// (GET /api/v1/streaming/budgets).
type indexerBudget struct {
	Indexer string      `json:"indexer"`
	Enabled bool        `json:"enabled"`
	Grabs   budgetCount `json:"grabs"`
	Queries budgetCount `json:"queries"`
}

type budgetCount struct {
	Limit     int  `json:"limit"`
	Remaining int  `json:"remaining"`
	Blocked   bool `json:"blocked"`
}

// reserved reports a budget down to the viewers' reserve.
func (b budgetCount) reserved() bool {
	return b.Limit > 0 && (b.Blocked || b.Remaining*premeasureReserveShare <= b.Limit)
}

// takeGrab claims a grab pre-measuring is about to make: false when the
// indexer is down to the viewers' reserve, else it is taken off the read
// budget at once, so two films at a time never both take the last grab
// above the reserve between two reads.
func (u *usenetService) takeGrab(indexer string) bool {
	return u.reserveGrab(choiceInfo{indexer: indexer}) != nil
}

// Hold one slot until we know whether the API requested the NZB. A fresh
// budget read supersedes this local reservation and must never be inflated.
func (u *usenetService) reserveGrab(info choiceInfo) func(*measurementCost) {
	noop := func(*measurementCost) {}
	if info.cached {
		return noop
	}
	r := &u.reserve
	r.mu.Lock()
	defer r.mu.Unlock()
	budget, ok := r.budgets[info.indexer]
	if !ok {
		return noop
	}
	if budget.Grabs.reserved() {
		return nil
	}
	budget.Grabs.Remaining--
	r.budgets[info.indexer] = budget
	at := r.at
	return func(cost *measurementCost) {
		if cost != nil {
			state := cost.state.Load()
			if state == costPaid || state == costUnknown {
				return
			}
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if b, ok := r.budgets[info.indexer]; ok && r.at == at {
			b.Grabs.Remaining++
			r.budgets[info.indexer] = b
		}
	}
}

type premeasureReserve struct {
	mu      sync.Mutex
	at      time.Time
	budgets map[string]indexerBudget
	warned  bool
}

// refreshReserve reads the budgets at most every premeasureBudgetTTL.
func (u *usenetService) refreshReserve(ctx context.Context) {
	r := &u.reserve
	r.mu.Lock()
	fresh := time.Since(r.at) < premeasureBudgetTTL
	r.mu.Unlock()
	if fresh || u.a.mm == nil {
		return
	}
	var list []indexerBudget
	err := u.a.mm.do(ctx, "GET", "/api/v1/streaming/budgets", nil, &list)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		if !r.warned {
			logf("premeasure: indexer budgets unavailable, keeping previous viewer reserve: %v", err)
			r.warned = true
		}
		// Retain last known budgets so a transient error never drops viewer
		// reserve protection; retry sooner than the normal TTL.
		r.at = time.Now().Add(-premeasureBudgetTTL + 30*time.Second)
		return
	}
	r.at = time.Now()
	r.warned = false
	r.budgets = make(map[string]indexerBudget, len(list))
	for _, budget := range list {
		r.budgets[budget.Indexer] = budget
	}
}

// grabsReserved reports an indexer whose remaining grabs are kept for
// viewers.
func (u *usenetService) grabsReserved(indexer string) bool {
	u.reserve.mu.Lock()
	defer u.reserve.mu.Unlock()
	budget, ok := u.reserve.budgets[indexer]
	return ok && budget.Grabs.reserved()
}

// grabsSpare is how many grabs an indexer has left for pre-measuring: -1
// when its budget is unknown, a very large number without a daily limit, 0
// when it is blocked.
func (u *usenetService) grabsSpare(indexer string) int {
	u.reserve.mu.Lock()
	defer u.reserve.mu.Unlock()
	budget, ok := u.reserve.budgets[indexer]
	switch {
	case !ok:
		return -1
	case budget.Grabs.Blocked:
		return 0
	case budget.Grabs.Limit <= 0:
		return math.MaxInt32
	}
	return max(budget.Grabs.Remaining, 0)
}

// indexerOff reports an indexer the budgets list as switched off.
func (u *usenetService) indexerOff(indexer string) bool {
	u.reserve.mu.Lock()
	defer u.reserve.mu.Unlock()
	budget, ok := u.reserve.budgets[indexer]
	return ok && !budget.Enabled
}

// queriesReserved names an enabled indexer whose remaining queries are kept
// for viewers, or "".
func (u *usenetService) queriesReserved() string {
	u.reserve.mu.Lock()
	defer u.reserve.mu.Unlock()
	for name, budget := range u.reserve.budgets {
		if budget.Enabled && budget.Queries.reserved() {
			return name
		}
	}
	return ""
}

// waitForQueries pauses pre-measuring while an indexer's queries are down to
// the viewers' reserve. It reports false when ctx ended or until passed
// (the next run is due; it checks the first screen without pausing).
// now is the night schedule's clock, the same clock until was computed from.
func (u *usenetService) waitForQueries(ctx context.Context, until time.Time, now func() time.Time) bool {
	logged := ""
	for {
		u.refreshReserve(ctx)
		if now().After(until) {
			return false
		}
		name := u.queriesReserved()
		if name == "" {
			return true
		}
		if name != logged {
			logf("premeasure: pausing, %s has a quarter or less of its daily queries left for viewers", name)
			logged = name
		}
		pause := min(premeasureReservePause, until.Sub(now()))
		if pause <= 0 {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pause):
		}
	}
}
