package stremio

import (
	"context"
	"os"
	"time"
)

// runCatalogRefresh builds the profile's snapshot soon after start when it
// has none or missed a night, retries until it has one, then rebuilds it
// every night. wakeCatalog makes it look at once.
func (a *addon) runCatalogRefresh(ctx context.Context, secrets Secrets) {
	script := catalogScript()
	if a.cfg.CatalogConfig == "" || a.cfg.CatalogSnapshot == "" || script == "" {
		return
	}
	at := catalogRefreshAt(a.cfg.KidsMode)
	due := func() bool {
		tried := time.Unix(0, a.catalogTried.Load())
		info, err := os.Stat(a.cfg.CatalogSnapshot)
		if err != nil || a.currentSnapshot() == nil {
			return true
		}
		// Settings newer than the snapshot (a new version's built-in
		// catalogs, or a local edit): rebuild now, once.
		if settings, err := os.Stat(a.cfg.CatalogConfig); err == nil && settings.ModTime().After(info.ModTime()) && tried.Before(settings.ModTime()) {
			return true
		}
		// Missed the last nightly run (the server was down then), and not
		// tried since: an unchanged or suspicious result keeps the old file.
		last := nextPremeasure(time.Now(), at).AddDate(0, 0, -1).Add(-time.Hour)
		return info.ModTime().Before(last) && tried.Before(last)
	}
	wait := catalogFirstDelay
	for {
		if !due() {
			wait = time.Until(nextPremeasure(time.Now(), at))
		}
		if !a.sleepCatalog(ctx, wait) {
			return
		}
		if a.lanePaused(ctx, LaneCatalogRefresh) {
			logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
			wait = time.Until(nextPremeasure(time.Now(), at))
			if wait <= 0 {
				wait = catalogRetry
			}
			continue
		}
		if !a.refreshScheduledCatalog(ctx, script, secrets, due) && ctx.Err() != nil {
			return
		}
		wait = catalogRetry
	}
}

// wakeCatalog makes runCatalogRefresh check now whether a build is due, instead
// of at its next planned time.
func (a *addon) wakeCatalog() {
	select {
	case a.catalogWake <- struct{}{}:
	default: // one is waiting already, or nothing builds catalogs here
	}
}

// sleepCatalog waits d or until wakeCatalog; false means ctx ended.
func (a *addon) sleepCatalog(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-a.catalogWake:
		return true
	case <-timer.C:
		return true
	}
}

// TMDBChanged builds waiting catalogs at once after the owner saved a TMDB
// key: without one there are no catalogs at all, and the next planned try can
// be an hour away.
func (s *Server) TMDBChanged() {
	for _, a := range s.profiles {
		a.wakeCatalog()
	}
}

// CatalogsMissTMDB reports catalogs that stay empty because Media Manager
// builds them and knows no TMDB key.
func (s *Server) CatalogsMissTMDB(ctx context.Context) bool {
	for _, a := range s.profiles {
		if a.catalogMissesTMDB(ctx, s.secrets) {
			return true
		}
	}
	return false
}

func (a *addon) catalogMissesTMDB(ctx context.Context, secrets Secrets) bool {
	return a.cfg.CatalogConfig != "" && a.cfg.CatalogSnapshot != "" && catalogScript() != "" && a.catalogTMDBToken(ctx, secrets) == ""
}

// refreshScheduledCatalog runs one scheduled rebuild after the Playback
// Shield allows background work. due is checked again after waiting because
// an owner-requested build may have finished meanwhile.
func (a *addon) refreshScheduledCatalog(ctx context.Context, script string, secrets Secrets, due func() bool) bool {
	if a.lanePaused(ctx, LaneCatalogRefresh) {
		logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
		return false
	}
	if !a.waitForPlaybackShield(ctx, time.Time{}) {
		return false
	}
	if a.lanePaused(ctx, LaneCatalogRefresh) {
		logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
		return false
	}
	if !due() {
		return false
	}
	a.refreshCatalog(ctx, script, secrets)
	return true
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
