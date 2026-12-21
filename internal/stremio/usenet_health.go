package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func healthKey(indexer, title, size, group string) string {
	return normalizeReleaseTitle(strings.TrimSuffix(indexer, "{DK}")) + "|" + normalizeReleaseTitle(title) + "|" + size + "|" + normalizeReleaseTitle(group)
}

func releaseHealthKey(release usenetRelease) string {
	return healthKey(release.Indexer, release.Title, release.value("size"), release.value("group"))
}
func (u *usenetService) loadHealth() {
	u.healthPath = filepath.Join(u.a.cfg.UsenetStateDir, "release-health.json")
	if u.loadHealthFromBackend() {
		return
	}
	raw, err := os.ReadFile(u.healthPath)
	if err == nil {
		var data struct {
			Version int                  `json:"version"`
			Blocked map[string]time.Time `json:"blocked"`
			Dead    map[string]time.Time `json:"dead"`
			Probed  map[string]time.Time `json:"probed"`
		}
		if json.Unmarshal(raw, &data) == nil && data.Version >= healthVersion {
			for key, at := range data.Dead {
				if strings.Count(key, "|") >= 3 && time.Since(at) < deadReleaseTTL {
					u.dead[key] = at
				}
			}
			for key, at := range data.Blocked {
				// Old health files used indexer|title. The current key includes
				// size and group so one bad duplicate does not hide a good copy.
				if (strings.Count(key, "|") >= 3 || strings.HasPrefix(key, fileHealthPrefix)) && time.Since(at) < blockedReleaseTTL {
					u.blocked[key] = at
				}
			}
			for key, at := range data.Probed {
				if strings.Count(key, "|") >= 3 && time.Since(at) < probedReleaseTTL {
					u.probed[key] = at
				}
			}
			// A failure is authoritative; never keep a contradictory success.
			for key := range u.blocked {
				delete(u.probed, key)
			}
			for key := range u.dead {
				delete(u.probed, key)
			}
		}
	}
}

// healthSnapshot is a copy of the release-health maps captured under u.mu.
type healthSnapshot struct {
	blocked map[string]time.Time
	dead    map[string]time.Time
	probed  map[string]time.Time
}

func cloneTimeMap(source map[string]time.Time) map[string]time.Time {
	if len(source) == 0 {
		return nil
	}
	cloned := make(map[string]time.Time, len(source))
	for key, at := range source {
		cloned[key] = at
	}
	return cloned
}

// queueHealthLocked prunes expired health entries and captures their maps so
// the caller can write release-health.json after releasing u.mu.
func (u *usenetService) queueHealthLocked() (uint64, healthSnapshot) {
	if u.healthBackend != nil {
		return 0, healthSnapshot{}
	}
	for key, at := range u.blocked {
		if time.Since(at) >= blockedReleaseTTL {
			delete(u.blocked, key)
		}
	}
	for key, at := range u.dead {
		if time.Since(at) >= deadReleaseTTL {
			delete(u.dead, key)
		}
	}
	for key, at := range u.probed {
		if time.Since(at) >= probedReleaseTTL {
			delete(u.probed, key)
		}
	}
	u.healthFileVersion++
	return u.healthFileVersion, healthSnapshot{
		blocked: cloneTimeMap(u.blocked),
		dead:    cloneTimeMap(u.dead),
		probed:  cloneTimeMap(u.probed),
	}
}

// writeHealth writes a health snapshot outside u.mu. Ordered versions ensure
// an older snapshot can never overwrite a newer one.
func (u *usenetService) writeHealth(version uint64, snapshot healthSnapshot) {
	if version == 0 || u.healthPath == "" {
		return
	}
	save := func() error {
		if err := os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
			return err
		}
		return writeJSONState(u.healthPath, struct {
			Version int                  `json:"version"`
			Blocked map[string]time.Time `json:"blocked"`
			Dead    map[string]time.Time `json:"dead"`
			Probed  map[string]time.Time `json:"probed"`
		}{healthVersion, snapshot.blocked, snapshot.dead, snapshot.probed}, 0o600)
	}
	if err := u.healthFileWriter.write(version, save); err != nil {
		logf("release-health snapshot failed: %v", err)
		u.healthRetrier.schedule(version, func() error { return u.healthFileWriter.write(version, save) })
	}
}
func (u *usenetService) isBlocked(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.blockedLocked(key)
}
func (u *usenetService) blockedLocked(key string) bool {
	if at, ok := u.dead[key]; ok && time.Since(at) < deadReleaseTTL {
		return true
	}
	at, ok := u.blocked[key]
	return ok && time.Since(at) < blockedReleaseTTL
}

// markReleaseDead hides a release whose Usenet articles are gone. Unlike
// blockRelease it survives a successful NZB probe, because an indexer can
// still serve the NZB long after the articles it lists have been removed.
func (u *usenetService) markReleaseDead(key, indexer, title string) {
	if title == "" || key == "" {
		return
	}
	now := time.Now()
	u.mu.Lock()
	u.dead[key] = now
	delete(u.probed, key)
	version, snapshot := u.queueHealthLocked()
	u.persistHealthUpsert(key, "dead", indexer, title, now, deadReleaseTTL)
	u.mu.Unlock()
	u.writeHealth(version, snapshot)
	if u.a != nil {
		u.a.invalidateRelease(title)
	}
	logf("Hiding dead release %s from %s for %s", title, indexer, deadReleaseTTL)
}
func (u *usenetService) clearDead(key string) {
	if key == "" {
		return
	}
	var version uint64
	var snapshot healthSnapshot
	u.mu.Lock()
	if _, ok := u.dead[key]; ok {
		delete(u.dead, key)
		version, snapshot = u.queueHealthLocked()
		u.persistHealthDelete(key)
	}
	u.mu.Unlock()
	u.writeHealth(version, snapshot)
}

// recordPrepareOutcome classifies a finished preparation even when the
// player already gave up waiting, so a release that failed while nobody was
// listening is still hidden from the next stream list.
func (u *usenetService) recordPrepareOutcome(id string, err error) {
	info := u.choice(id)
	if info.healthKey == "" {
		return
	}
	switch {
	case err == nil:
		u.clearDead(info.healthKey)
		clearAutomaticReleaseFailure(info.target, info.title)
	case errors.Is(err, errDeadRelease):
		u.markReleaseDead(info.healthKey, info.indexer, info.title)
	default:
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		if !countablePrepareFailure(err) {
			return
		}
		var backend ReleaseFailureBackend
		if u.a != nil {
			backend = u.a.failures
		}
		if noteAutomaticReleaseFailure(context.Background(), backend, info.target, info.title, "Klargøringen mislykkedes gentagne gange") {
			if u.a != nil {
				u.a.invalidateRelease(info.title)
			}
			logf("Hiding repeatedly failing release %s for %s", info.title, info.target.stremioID())
		}
	}
}
func (u *usenetService) recentlyProbed(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	at, ok := u.probed[key]
	return ok && time.Since(at) < probedReleaseTTL
}
func (u *usenetService) blockRelease(key, indexer, title string) {
	if title == "" || key == "" {
		return
	}
	now := time.Now()
	u.mu.Lock()
	if at, dead := u.dead[key]; dead && now.Sub(at) < deadReleaseTTL {
		u.mu.Unlock()
		return
	}
	u.blocked[key] = now
	delete(u.probed, key)
	version, snapshot := u.queueHealthLocked()
	u.persistHealthUpsert(key, "blocked", indexer, title, now, blockedReleaseTTL)
	u.mu.Unlock()
	u.writeHealth(version, snapshot)
	if u.a != nil {
		u.a.invalidateRelease(title)
	}
	logf("Hiding unavailable release %s from %s", title, indexer)
}
func (u *usenetService) markReleaseHealthy(key string) {
	if key == "" {
		return
	}
	now := time.Now()
	u.mu.Lock()
	delete(u.blocked, key)
	u.probed[key] = now
	version, snapshot := u.queueHealthLocked()
	u.persistHealthUpsert(key, "probed", "", "", now, probedReleaseTTL)
	u.mu.Unlock()
	u.writeHealth(version, snapshot)
}

// errDeadRelease marks a release whose articles are gone from Usenet
// (Media Manager answers 422); retrying the same NZB cannot succeed.
var errDeadRelease = errors.New("dele af filen mangler på Usenet")

func blockablePrepareError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var failure *prepareFailure
	if errors.As(err, &failure) && failure.skipBlock {
		return false
	}
	message := err.Error()
	// Records saved before the Danish texts still hold the English words.
	for _, transient := range []string{"expired", "interrupted", "udløbet", "afbrudt"} {
		if strings.Contains(message, transient) {
			return false
		}
	}
	return true
}
