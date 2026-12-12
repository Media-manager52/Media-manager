package stremio

type providerLimit uint8

const (
	budgetLimit providerLimit = iota + 1
	unavailableLimit
)

// noteCompleteness remembers, per title, whether the last search left a slow
// provider loading (the list may still miss its uploads) and whether an
// indexer had reached its limit or did not answer.
func (u *usenetService) noteCompleteness(t target, providers []sourceProvider) {
	incomplete := false
	var limited providerLimit
	for _, provider := range providers {
		incomplete = incomplete || provider.State == "deferred"
		// An indexer at its limit or not answering left its uploads out.
		switch provider.State {
		case "budget_exhausted":
			limited = max(limited, budgetLimit)
		case "unavailable":
			limited = unavailableLimit
		}
	}
	key := t.Kind + ":" + t.stremioID()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.incomplete == nil || len(u.incomplete) >= 4096 {
		u.incomplete = map[string]bool{}
	}
	if u.limited == nil || len(u.limited) >= 4096 {
		u.limited = map[string]providerLimit{}
	}
	if incomplete {
		u.incomplete[key] = true
	} else {
		delete(u.incomplete, key)
	}
	if limited != 0 {
		u.limited[key] = limited
	} else {
		delete(u.limited, key)
	}
}

// wasLimited reports whether the last search for key missed an indexer that
// had reached its limit or did not answer.
func (u *usenetService) wasLimited(key string) bool {
	return u.providerLimitFor(key) != 0
}

func (u *usenetService) providerLimitFor(key string) providerLimit {
	if u == nil {
		return 0
	}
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
