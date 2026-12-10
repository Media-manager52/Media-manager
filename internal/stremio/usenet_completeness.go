package stremio

// noteCompleteness remembers, per title, whether the last search left a slow
// provider loading (the list may still miss its uploads) and whether an
// indexer had reached its limit or did not answer.
func (u *usenetService) noteCompleteness(t target, providers []sourceProvider) {
	incomplete, limited := false, false
	for _, provider := range providers {
		incomplete = incomplete || provider.State == "deferred"
		// An indexer at its limit or not answering left its uploads out.
		limited = limited || provider.State == "budget_exhausted" || provider.State == "unavailable"
	}
	key := t.Kind + ":" + t.stremioID()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.incomplete == nil || len(u.incomplete) >= 4096 {
		u.incomplete = map[string]bool{}
	}
	if u.limited == nil || len(u.limited) >= 4096 {
		u.limited = map[string]bool{}
	}
	if incomplete {
		u.incomplete[key] = true
	} else {
		delete(u.incomplete, key)
	}
	if limited {
		u.limited[key] = true
	} else {
		delete(u.limited, key)
	}
}

// wasLimited reports whether the last search for key missed an indexer that
// had reached its limit or did not answer.
func (u *usenetService) wasLimited(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.limited[key]
}

// wasIncomplete reports whether the last search for key left a provider
// loading in the background.
func (u *usenetService) wasIncomplete(key string) bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.incomplete[key]
}
