package stremio

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	maxTitlePages     = 2048
	maxTitleBytes     = 32 << 20
	titleRefreshAhead = 30 * time.Minute
)

type titleEntry struct {
	body     []byte
	until    time.Time
	complete bool
}

func (e titleEntry) needsRefresh(now time.Time) bool {
	return !now.Before(e.until) || (e.complete && now.Add(titleRefreshAhead).After(e.until))
}

// errNoTitle means the metadata services answered, and know no such title of
// this type. An app may ask for a film as a series, again and again.
var errNoTitle = errors.New("TMDB has no unambiguous metadata match")

// A title nobody knows is not looked up again for this long.
const titleMissTTL = 2 * time.Minute

type titleCache struct {
	mu      sync.Mutex
	entries map[string]titleEntry
	missing map[string]time.Time
	loading map[string]chan struct{}
	bytes   int
	dirty   bool
}

func (c *titleCache) entry(key string) titleEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *titleCache) get(key string) ([]byte, bool) {
	e := c.entry(key)
	if !time.Now().Before(e.until) {
		return nil, false
	}
	return e.body, true
}

func (c *titleCache) noteMissing(key string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for old, until := range c.missing {
		if !now.Before(until) {
			delete(c.missing, old)
		}
	}
	if c.missing == nil || len(c.missing) >= maxTitlePages {
		c.missing = make(map[string]time.Time)
	}
	c.missing[key] = now.Add(titleMissTTL)
}

func (c *titleCache) put(key string, body []byte, ttl time.Duration) {
	if len(body) > maxTitleBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]titleEntry)
	}
	c.bytes -= len(c.entries[key].body)
	delete(c.entries, key)
	// Evict the next page to expire, keeping the rest warm.
	for len(c.entries) >= maxTitlePages || c.bytes+len(body) > maxTitleBytes {
		var victim string
		var earliest time.Time
		for k, e := range c.entries {
			if earliest.IsZero() || e.until.Before(earliest) {
				victim, earliest = k, e.until
			}
		}
		c.bytes -= len(c.entries[victim].body)
		delete(c.entries, victim)
	}
	c.entries[key] = titleEntry{body, time.Now().Add(ttl), ttl == metaCacheTTL}
	c.bytes += len(body)
	c.dirty = true
}

// Browsing and opening the same title share a fetch. A cancelled waiter can
// leave immediately. If the leader failed, a viewer retries with full fallback.
func (a *addon) loadTitlePage(ctx context.Context, kind, id string, background bool) ([]byte, error) {
	c := &a.metaCache
	key := kind + ":" + id
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		c.mu.Lock()
		e := c.entries[key]
		now := time.Now()
		fresh := now.Before(e.until)
		refresh := fresh && e.needsRefresh(now)
		if fresh && (!background || !refresh) {
			c.mu.Unlock()
			if refresh {
				a.queueTitle(kind, id)
			}
			return e.body, nil
		}
		if now.Before(c.missing[key]) {
			c.mu.Unlock()
			return nil, errNoTitle
		}
		if done := c.loading[key]; done != nil {
			c.mu.Unlock()
			if background {
				return nil, nil
			}
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if c.loading == nil {
			c.loading = make(map[string]chan struct{})
		}
		done := make(chan struct{})
		c.loading[key] = done
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			delete(c.loading, key)
			close(done)
			c.mu.Unlock()
		}()
		body, err := a.fetchTitlePage(ctx, kind, id, background)
		if errors.Is(err, errNoTitle) {
			logf("meta %s: no such %s", id, kind)
			c.noteMissing(key, time.Now())
		}
		return body, err
	}
}

type titleRequest struct {
	profile  *addon
	kind, id string
}

// One metadata-only worker across both profiles. No stream search, indexer,
// release selection or AltMount work belongs on this path.
type titleQueue struct {
	jobs    chan titleRequest
	pending sync.Map
	budget  prewarmBudget
}

func startTitlePages(ctx context.Context, profiles []*addon) {
	var q *titleQueue
	if env("TITLE_PREFETCH", "true") == "true" {
		q = &titleQueue{jobs: make(chan titleRequest, 24), budget: prewarmBudget{limit: 240}}
		go q.run(ctx)
	}
	for _, a := range profiles {
		a.titleQueue = q
		a.startTitleStore(ctx)
	}
}

// queueTitlePages fetches the first cards' title pages ahead of time. An empty
// kind means the row mixes films and series, and each card tells its own.
func (a *addon) queueTitlePages(ctx context.Context, kind string, metas []map[string]any) {
	if a.titleQueue == nil {
		return
	}
	hidden, _ := ctx.Value(teenExclusions{}).(map[string]bool)
	remaining := 3
	for _, meta := range metas {
		id, _ := meta["id"].(string)
		if hidden[id] {
			continue
		}
		cardKind := kind
		if cardKind == "" {
			cardKind, _ = meta["type"].(string)
		}
		a.queueTitle(cardKind, id)
		remaining--
		if remaining == 0 {
			break
		}
	}
}

func (a *addon) queueTitle(kind, id string) {
	q := a.titleQueue
	if q == nil || (kind != "movie" && kind != "series") || !imdbIDPattern.MatchString(id) || !a.kidsAllowed(target{Kind: kind, IMDb: id}) {
		return
	}
	entry := a.metaCache.entry(kind + ":" + id)
	if !entry.needsRefresh(time.Now()) {
		return
	}
	job := titleRequest{a, kind, id}
	if _, exists := q.pending.LoadOrStore(job, true); exists {
		return
	}
	select {
	case q.jobs <- job:
	default:
		q.pending.Delete(job)
	}
}

func (q *titleQueue) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-q.jobs:
			if q.warm(ctx, job) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
			q.pending.Delete(job)
		}
	}
}

func (q *titleQueue) warm(ctx context.Context, job titleRequest) bool {
	a := job.profile
	if ctx.Err() != nil || !a.kidsAllowed(target{Kind: job.kind, IMDb: job.id}) {
		return false
	}
	e := a.metaCache.entry(job.kind + ":" + job.id)
	now := time.Now()
	if !e.needsRefresh(now) {
		return false
	}
	if !q.budget.take(now) {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	_, _ = a.loadTitlePage(probe, job.kind, job.id, true)
	return true
}
