package stremio

// A release can occur in several episodes and viewer variants. Match the
// release name already used to group copies, even if a choice has expired.
func (a *addon) invalidateRelease(title string) {
	if a.usenet != nil {
		a.usenet.invalidateRawRelease(title)
	}
	name := normalizeReleaseTitle(title)
	if name == "" {
		a.invalidateStreams()
		return
	}
	a.streamsMu.Lock()
	defer a.streamsMu.Unlock()
	for key, entry := range a.streamsCache {
		for _, card := range entry.streams {
			if streamReleaseKey(card) == name {
				delete(a.streamsCache, key)
				break
			}
		}
	}
	// The result of a running search isn't known yet. Check it at insertion.
	for _, load := range a.streamLoads {
		if load.stale {
			continue
		}
		if len(load.invalid) >= streamCacheLimit {
			load.stale = true
			continue
		}
		if load.invalid == nil {
			load.invalid = map[string]bool{}
		}
		load.invalid[name] = true
	}
}

func (load *streamLoad) rejects(entry streamCacheEntry) bool {
	if load.stale {
		return true
	}
	if len(load.invalid) != 0 {
		for _, card := range entry.streams {
			if load.invalid[streamReleaseKey(card)] {
				return true
			}
		}
	}
	return false
}
