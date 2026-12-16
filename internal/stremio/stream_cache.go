package stremio

import (
	"context"
	"time"
)

// A load lives only while an upstream request is running. Invalidations
// during that request must also prevent it from refilling the cache.
type streamLoad struct {
	preview      []map[string]any // guarded by streamsMu, valid only during the search
	done         chan struct{}    // guarded by streamsMu
	searchFailed bool             // set before the search result is received
	stale        bool             // guarded by streamsMu
	invalid      map[string]bool  // guarded by streamsMu
}

const streamCacheLimit = 512

func (a *addon) startStreamLoad(ctx context.Context, key string) (*streamLoad, []map[string]any, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		a.streamsMu.Lock()
		if cached, ok := a.streamsCache[key]; ok && time.Now().Before(cached.until) {
			a.streamsMu.Unlock()
			return nil, cached.streams, nil
		}
		if active := a.streamLoads[key]; active != nil {
			if active.preview != nil && !active.rejects(streamCacheEntry{streams: active.preview}) {
				cards := active.preview
				a.streamsMu.Unlock()
				return nil, cards, nil
			}
			done := active.done
			a.streamsMu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		if a.streamLoads == nil {
			a.streamLoads = make(map[string]*streamLoad)
		}
		load := &streamLoad{done: make(chan struct{})}
		a.streamLoads[key] = load
		a.streamsMu.Unlock()
		return load, nil, nil
	}
}

func (a *addon) finishStreamLoad(key string, load *streamLoad) {
	a.streamsMu.Lock()
	delete(a.streamLoads, key)
	close(load.done)
	a.streamsMu.Unlock()
}

func (a *addon) cacheStreams(key string, load *streamLoad, entry streamCacheEntry) bool {
	a.streamsMu.Lock()
	defer a.streamsMu.Unlock()
	if load.rejects(entry) {
		return false
	}
	delete(a.streamsCache, key)
	if len(a.streamsCache) >= streamCacheLimit {
		// Discard expired results first. Keep other viewers' usable lists.
		now := time.Now()
		var earliest string
		var until time.Time
		for k, v := range a.streamsCache {
			if !v.until.After(now) {
				delete(a.streamsCache, k)
				continue
			}
			if until.IsZero() || v.until.Before(until) {
				earliest, until = k, v.until
			}
		}
		if len(a.streamsCache) >= streamCacheLimit {
			delete(a.streamsCache, earliest)
		}
	}
	a.streamsCache[key] = entry
	return true
}

func (a *addon) streamsFor(ctx context.Context, t target) ([]map[string]any, error) {
	key := t.Kind + ":" + t.stremioID()
	// Lists differ by device preference and Dolby Vision support.
	cacheKey := key + viewerCacheSuffix(ctx)
	load, cached, err := a.startStreamLoad(ctx, cacheKey)
	if load == nil {
		return cached, err
	}
	if a.cfg.ReadyFirst && a.usenet != nil && (t.Kind == "movie" || t.Kind == "series") && ctx.Value(noListPrewarm{}) == nil {
		return a.previewStreams(ctx, t, cacheKey, load)
	}
	return a.completeStreams(ctx, t, cacheKey, load, nil)
}

func (a *addon) completeStreams(ctx context.Context, t target, cacheKey string, load *streamLoad, preview func([]managedFile, []map[string]any)) ([]map[string]any, error) {
	key := t.Kind + ":" + t.stremioID()
	defer a.finishStreamLoad(cacheKey, load)
	streams, err := a.loadStreams(ctx, t, load, preview)
	streams = a.withoutDolbyVisionOnly(ctx, streams)
	if ctx.Err() != nil {
		// Never poison the cache with a truncated or empty list when the
		// viewer disconnected mid-search.
		return streams, ctx.Err()
	}
	hadReady := anyStartsAtOnce(streams)
	a.orderProfileStreams(streams)
	viewer := viewerFrom(ctx)
	orderForPreferences(streams, nil, nil, viewer.Device, viewer.Language, a.cfg.KidsMode)
	if a.cfg.ReadyFirst && a.usenet != nil {
		streams = a.tvChoices(streams)
	} else if (viewer.Device != "" || viewer.Language != "") && a.usenet != nil {
		streams = labelChoices(streams)
	}
	if err != nil {
		return streams, err
	}
	ttl := 5 * time.Minute
	if len(streams) == 0 || load.searchFailed || a.usenet.wasIncomplete(key) {
		// A provider such as OldBoys was still loading: reopening the title
		// soon should show its releases instead of this list for 5 minutes.
		ttl = 30 * time.Second
	} else if a.usenet.providerLimitFor(key) == unavailableLimit {
		// Retry a transient outage on reopen. A spent budget alone can wait.
		ttl = 90 * time.Second
	}
	a.cacheStreams(cacheKey, load, streamCacheEntry{streams: streams, until: time.Now().Add(ttl)})
	// An incomplete list may still be missing the Danish releases of a slow
	// provider; preparing its top card could be the wrong file.
	if !load.searchFailed && a.usenet != nil && ctx.Value(noListPrewarm{}) == nil && !a.usenet.wasIncomplete(key) {
		// Ready-first lists use the owner's measurement setting. No speculative
		// grab is needed if the viewer already has a playable file.
		if a.cfg.ReadyFirst && (!a.measureOnOpen() || hadReady) {
			return streams, nil
		}
		var claimed string
		if !a.playbackShieldActive() {
			// Speculative preparation of the top card is background work;
			// under the Playback Shield only the viewer-facing measurement
			// below runs, capped at one choice (measureChoices).
			claimed = a.usenet.prewarmList(t, streams)
		}
		a.usenet.measureList(t, streams, claimed)
	}
	return streams, nil
}

func (a *addon) invalidateStreams() {
	if a.usenet != nil {
		a.usenet.invalidateRawSearches()
	}
	a.streamsMu.Lock()
	clear(a.streamsCache)
	for _, load := range a.streamLoads {
		load.stale = true
	}
	a.streamsMu.Unlock()
}
