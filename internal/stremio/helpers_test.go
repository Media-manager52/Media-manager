package stremio

import "net/http"

// routes serves one profile with request logging, the way the profile
// router serves it in production.
func (a *addon) routes() http.Handler {
	return logProfileRequests(func() []string { return []string{a.cfg.AddonToken} }, a.routeMux())
}
