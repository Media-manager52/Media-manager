package stremio

import (
	"context"
	"time"
)

// rawSearchEntry holds viewer-independent grouped & merged Usenet candidates
// for one target (before Dolby Vision and device-specific ordering), so viewers
// with different device or Dolby Vision preferences share one upstream search
// and one AltMount health pass.
type rawSearchEntry struct {
	entries []streamEntry
	until   time.Time
}

type rawSearchLoad struct {
	done    chan struct{}
	stale   bool
	invalid map[string]bool
	entries []streamEntry
	err     error
	// abandoned: the viewer who was searching left, so those waiting must
	// search themselves instead of sharing the cut-off answer.
	abandoned bool
}

const rawSearchCacheLimit = 512

func cloneStreamEntries(entries []streamEntry) []streamEntry {
	if len(entries) == 0 {
		return nil
	}
	out := make([]streamEntry, len(entries))
	for i, entry := range entries {
		cloned := entry
		if len(entry.release.Facts) > 0 {
			facts := make([]releaseFact, len(entry.release.Facts))
			for j, fact := range entry.release.Facts {
				if len(fact.Values) > 0 {
					fact.Values = append([]string(nil), fact.Values...)
				}
				facts[j] = fact
			}
			cloned.release.Facts = facts
		}
		out[i] = cloned
	}
	return out
}

func (load *rawSearchLoad) rejects(entries []streamEntry) bool {
	if load.stale {
		return true
	}
	if len(load.invalid) == 0 {
		return false
	}
	for _, entry := range entries {
		if load.invalid[normalizeReleaseTitle(entry.release.Title)] {
			return true
		}
	}
	return false
}

func (u *usenetService) dropRawSearch(key string) {
	if u == nil {
		return
	}
	u.rawMu.Lock()
	delete(u.rawCache, key)
	if load := u.rawLoads[key]; load != nil {
		load.stale = true
	}
	u.rawMu.Unlock()
}

func (u *usenetService) invalidateRawSearches() {
	if u == nil {
		return
	}
	u.rawMu.Lock()
	clear(u.rawCache)
	for _, load := range u.rawLoads {
		load.stale = true
	}
	u.rawMu.Unlock()
}

func (u *usenetService) invalidateRawRelease(title string) {
	if u == nil {
		return
	}
	name := normalizeReleaseTitle(title)
	if name == "" {
		u.invalidateRawSearches()
		return
	}
	u.rawMu.Lock()
	defer u.rawMu.Unlock()
	for key, cached := range u.rawCache {
		for _, entry := range cached.entries {
			if normalizeReleaseTitle(entry.release.Title) == name {
				delete(u.rawCache, key)
				break
			}
		}
	}
	for _, load := range u.rawLoads {
		if load.stale {
			continue
		}
		if len(load.invalid) >= rawSearchCacheLimit {
			load.stale = true
			continue
		}
		if load.invalid == nil {
			load.invalid = map[string]bool{}
		}
		load.invalid[name] = true
	}
}

// sharedRawSearchEntries returns viewer-independent merged stream entries for t,
// coalescing concurrent callers with different device/DV preferences into a
// single upstream search and caching the raw entries briefly.
func (u *usenetService) sharedRawSearchEntries(ctx context.Context, t target) ([]streamEntry, error) {
	if ctx.Value(backgroundSearch{}) != nil {
		return u.fetchRawSearchEntries(ctx, t)
	}
	key := t.Kind + ":" + t.stremioID()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u.rawMu.Lock()
		if cached, ok := u.rawCache[key]; ok && time.Now().Before(cached.until) {
			entries := cloneStreamEntries(cached.entries)
			u.rawMu.Unlock()
			return u.filterLiveRawEntries(t, entries), nil
		}
		active := u.rawLoads[key]
		if active == nil {
			break
		}
		u.rawMu.Unlock()
		select {
		case <-active.done:
			if active.abandoned {
				continue
			}
			if active.err != nil {
				return nil, active.err
			}
			return u.filterLiveRawEntries(t, cloneStreamEntries(active.entries)), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	// rawMu is still held: nobody else is searching for this title.
	if u.rawLoads == nil {
		u.rawLoads = map[string]*rawSearchLoad{}
	}
	load := &rawSearchLoad{done: make(chan struct{})}
	u.rawLoads[key] = load
	u.rawMu.Unlock()

	entries, err := u.fetchRawSearchEntries(ctx, t)
	load.entries = cloneStreamEntries(entries)
	load.err = err
	load.abandoned = ctx.Err() != nil

	u.rawMu.Lock()
	if err == nil && len(entries) > 0 && !load.abandoned && !load.rejects(entries) {
		ttl := 5 * time.Minute
		if u.wasIncomplete(key) {
			ttl = 30 * time.Second
		} else if u.providerLimitFor(key) == unavailableLimit {
			ttl = 90 * time.Second
		}
		if u.rawCache == nil {
			u.rawCache = map[string]rawSearchEntry{}
		}
		u.evictRawCacheLocked()
		u.rawCache[key] = rawSearchEntry{entries: cloneStreamEntries(entries), until: time.Now().Add(ttl)}
	}
	delete(u.rawLoads, key)
	close(load.done)
	u.rawMu.Unlock()
	return u.filterLiveRawEntries(t, entries), err
}

func (u *usenetService) evictRawCacheLocked() {
	if len(u.rawCache) < rawSearchCacheLimit {
		return
	}
	now := time.Now()
	var earliest string
	var until time.Time
	for k, v := range u.rawCache {
		if !v.until.After(now) {
			delete(u.rawCache, k)
			continue
		}
		if until.IsZero() || v.until.Before(until) {
			earliest, until = k, v.until
		}
	}
	if len(u.rawCache) >= rawSearchCacheLimit && earliest != "" {
		delete(u.rawCache, earliest)
	}
}

func (u *usenetService) filterLiveRawEntries(t target, entries []streamEntry) []streamEntry {
	if len(entries) == 0 {
		return entries
	}
	kept := entries[:0]
	for _, entry := range entries {
		title := entry.release.Title
		if u.isBlocked(releaseHealthKey(entry.release)) || releaseBannedFor(t, title) || releaseFailedFor(t, title) {
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}
