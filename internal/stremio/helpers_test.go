package stremio

import "net/http"

// routes serves one profile with request logging, the way the profile
// router serves it in production.
func (a *addon) routes() http.Handler {
	return logProfileRequests(func() []string { return []string{a.cfg.AddonToken} }, a.routeMux())
}

func ptr(s string) *string { return &s }

// isPremeasured reports a film recorded as pre-measured.
func (u *usenetService) isPremeasured(imdb string) bool {
	u.premeasured.mu.Lock()
	defer u.premeasured.mu.Unlock()
	_, ok := u.premeasured.films[imdb]
	return ok
}

// reset clears a prewarm budget between tests.
func (b *prewarmBudget) reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.day, b.used = "", 0
}
