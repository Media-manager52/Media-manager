package stremio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type sourceSample struct {
	Status    string    `json:"status"`
	Samples   int       `json:"samples"`
	CheckedAt time.Time `json:"checked_at"`
}
type sourceProbeEntry struct {
	result sourceSample
	until  time.Time
	done   chan struct{}
}
type playbackProbes struct {
	mu      sync.Mutex
	entries map[string]*sourceProbeEntry
	active  int
}

// Sample only a file the viewer actually plays. Seek requests share a sample;
// an unavailable check is diagnostic and never permanently hides the source.
func (a *addon) sampleSource(r *http.Request, raw string) {
	if !a.cfg.SourceProbe || r.Method == http.MethodHead || a.mm == nil {
		return
	}
	a.probes.mu.Lock()
	now := time.Now()
	if a.probes.entries == nil {
		a.probes.entries = map[string]*sourceProbeEntry{}
	}
	for path, entry := range a.probes.entries {
		select {
		case <-entry.done:
			if now.After(entry.until) {
				delete(a.probes.entries, path)
			}
		default:
		}
	}
	entry := a.probes.entries[raw]
	if entry == nil && len(a.probes.entries) < 512 && a.probes.active < 4 {
		entry = &sourceProbeEntry{done: make(chan struct{})}
		a.probes.entries[raw] = entry
		a.probes.active++
		a.probes.mu.Unlock()
		go func() {
			work, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4500*time.Millisecond)
			var result sourceSample
			err := a.mm.do(work, "POST", "/api/v1/streaming/probe", map[string]string{"path": raw}, &result)
			cancel()
			if err != nil {
				result = sourceSample{Status: "unavailable", CheckedAt: time.Now()}
			}
			ttl := 30 * time.Second
			if result.Status == "sampled" {
				ttl = 10 * time.Minute
			}
			a.probes.mu.Lock()
			entry.result, entry.until = result, time.Now().Add(ttl)
			a.probes.active--
			close(entry.done)
			a.probes.mu.Unlock()
			logf("Playback source sample: status=%s ranges=%d", result.Status, result.Samples)
			if a.usenet != nil && a.usenet.sourceUnhealthy(context.Background(), raw) {
				a.usenet.evictPreparedByPath(raw)
			}
		}()
		return
	}
	a.probes.mu.Unlock()
}

// sourceUnhealthy asks Media Manager whether AltMount marked a prepared file
// as degraded (missing segments zero-filled during streaming) or corrupted.
// Fails open on errors or unknown status so playback is never blocked when the
// health check cannot run.
func (u *usenetService) sourceUnhealthy(ctx context.Context, raw string) bool {
	if u == nil || u.a == nil {
		return false
	}
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	// A confirmed fault also applies to an older link to this exact file.
	if u.isBlocked(fileHealthKey(prepared)) {
		return true
	}
	status := u.recordedHealth(ctx, prepared)
	return status == "degraded" || status == "corrupted"
}

// recordedHealth is AltMount's own verdict on a prepared file, or "" when it
// has none or cannot be asked.
func (u *usenetService) recordedHealth(ctx context.Context, prepared string) string {
	if u.a == nil || u.a.mm == nil {
		return ""
	}
	work, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var result struct {
		Status string `json:"status"`
	}
	endpoint := "/api/v1/streaming/health?path=" + url.QueryEscape(prepared)
	if err := u.a.mm.do(work, http.MethodGet, endpoint, nil, &result); err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(result.Status))
}

// isStartRange reports whether an HTTP Range header starts at byte 0 (or is
// absent), meaning the player is opening the file from the beginning and can
// safely switch to a healthy fallback without breaking an active demuxer.
func isStartRange(header string) bool {
	h := strings.TrimSpace(header)
	return h == "" || strings.HasPrefix(h, "bytes=0-")
}

// markUnhealthyChoice forgets a prepared file that AltMount marked degraded or
// corrupted, blocks the release from future stream lists and fallbacks, and
// transitions any durable choice record still pointing at raw into a
// fallback-safe failure so tryFallback does not re-bind the broken file and
// can still reserve its single alternate attempt.
func (u *usenetService) markUnhealthyChoice(id, raw string, info choiceInfo) {
	if u == nil {
		return
	}
	u.hideUnhealthyFileExcept(raw, info, id)
	if !releaseIDPattern.MatchString(id) {
		return
	}
	u.lockRecordIdle(id)
	old := u.streams[id]
	if old == nil {
		if data, err := os.ReadFile(u.recordPath(id)); err == nil {
			var saved preparedStream
			if json.Unmarshal(data, &saved) == nil {
				saved.done = make(chan struct{})
				close(saved.done)
				old = &saved
			}
		}
	}
	if old != nil {
		select {
		case <-old.done:
		default:
			u.mu.Unlock()
			return
		}
		if old.URL != "" && old.URL != raw {
			u.mu.Unlock()
			return
		}
	}
	next := &preparedStream{
		Error:        errDeadRelease.Error(),
		At:           time.Now(),
		FallbackSafe: true,
		done:         make(chan struct{}),
	}
	if old != nil {
		next.Target = old.Target
		next.Choice = old.Choice
		next.FallbackAttempt = old.FallbackAttempt
		next.FallbackConsumed = old.FallbackConsumed
	} else if info.target.Kind != "" {
		t := info.target
		next.Target = &t
		next.Choice = storeChoice(info)
	}
	close(next.done)
	u.streams[id] = next
	pending := u.queueRecordLocked(id, next)
	u.mu.Unlock()
	if writeErr := u.writeRecord(pending); writeErr == nil || replacementCommitted(writeErr) {
		return
	}
	// Keep the previous in-memory record when the disk write failed.
	u.mu.Lock()
	if u.streams[id] == next {
		if old != nil {
			u.streams[id] = old
		} else {
			delete(u.streams, id)
		}
	}
	u.mu.Unlock()
}

// A saved pack link has no provider health key. Quarantine the exact file
// for the ordinary temporary block period, including across restarts.
// Use a separate namespace and never store a mount path in release health.
const fileHealthPrefix = "file-sha256:"

func fileHealthKey(prepared string) string {
	digest := sha256.Sum256([]byte(prepared))
	return fileHealthPrefix + hex.EncodeToString(digest[:])
}

// evictPreparedByPath removes cached ready-file entries pointing at raw and
// clears matching lists so degraded files stop showing as ready.
func (u *usenetService) evictPreparedByPath(raw string) {
	u.evictPreparedByPathExcept(raw, "")
}

func (u *usenetService) evictPreparedByPathExcept(raw, keepID string) {
	if u == nil || raw == "" {
		return
	}
	prepared, ok := preparedPath(raw)
	if !ok {
		return
	}
	type removal struct {
		id string
		ch chan struct{}
	}
	var removals []removal
	var writes []recordWrite
	var changed []string
	var persistBlockedAt time.Time
	var healthVersion uint64
	var health healthSnapshot
	u.mu.Lock()
	if u.blocked == nil {
		u.blocked = make(map[string]time.Time)
	}
	healthKey := fileHealthKey(prepared)
	if !u.blockedLocked(healthKey) {
		persistBlockedAt = time.Now()
		u.blocked[healthKey] = persistBlockedAt
		if u.healthPath != "" {
			healthVersion, health = u.queueHealthLocked()
		}
	}
	for id, stream := range u.streams {
		if id == keepID || stream == nil || stream.Error != "" || stream.URL == "" || u.fallbackPending[id] != nil {
			continue
		}
		select {
		case <-stream.done:
		default:
			continue
		}
		if streamPath, ok := preparedPath(stream.URL); ok && streamPath == prepared {
			if stream.FallbackAttempt != "" {
				next := &preparedStream{
					Error:            errDeadRelease.Error(),
					At:               time.Now(),
					Target:           stream.Target,
					Choice:           stream.Choice,
					FallbackAttempt:  stream.FallbackAttempt,
					FallbackConsumed: stream.FallbackConsumed,
					FallbackSafe:     true,
					done:             make(chan struct{}),
				}
				close(next.done)
				u.streams[id] = next
				writes = append(writes, u.queueRecordLocked(id, next))
				continue
			}
			if ch, ok := u.beginRecordRemovalLocked(id); ok {
				delete(u.streams, id)
				removals = append(removals, removal{id: id, ch: ch})
			}
		}
	}
	for _, pack := range u.history.Packs {
		if measuredUpload(pack.URL, prepared, true) && pack.Release != "" {
			changed = append(changed, pack.Release)
		}
	}
	for key, path := range u.preparedTitles {
		if path == prepared || path == raw {
			u.forgetPreparedSizeLocked(path)
			delete(u.preparedTitles, key)
			changed = append(changed, key)
		}
	}
	if !persistBlockedAt.IsZero() {
		u.persistHealthUpsert(healthKey, "blocked", "", "", persistBlockedAt, blockedReleaseTTL)
	}
	u.mu.Unlock()
	for _, item := range removals {
		u.finishRecordRemoval(item.id, item.ch)
	}
	for _, record := range writes {
		if err := u.writeRecord(record); err != nil {
			logf("Could not persist preserved fallback reservation: %v", err)
		}
	}
	u.writeHealth(healthVersion, health)
	u.premeasured.mu.Lock()
	for _, film := range u.premeasured.films {
		if film.Release != "" && measuredUpload(film.Path, prepared, true) {
			changed = append(changed, film.Release)
		}
	}
	u.premeasured.mu.Unlock()
	u.forgetPremeasured("", prepared)
	if u.a != nil {
		for _, title := range changed {
			u.a.invalidateRelease(title)
		}
	}
}

func (u *usenetService) hideUnhealthyFile(raw string, info choiceInfo) {
	u.hideUnhealthyFileExcept(raw, info, "")
}

func (u *usenetService) hideUnhealthyFileExcept(raw string, info choiceInfo, keepID string) {
	u.hideCorruptedUpload(keepID, raw, info) // first: evicting forgets whose file it is
	u.evictPreparedByPathExcept(raw, keepID)
	if !info.seasonPack {
		u.evictPrepared(info.title)
	}
	if info.seasonPack && u.a != nil {
		u.a.dropStreams(info.target)
	}
	if info.healthKey == "" && info.title != "" && u.a != nil {
		u.a.invalidateRelease(info.title)
	}
	u.blockRelease(info.healthKey, info.indexer, info.title)
}

// hideCorruptedUpload hides an upload for a week when AltMount calls its own
// file corrupted, and reports whether it did. AltMount never changes that
// verdict, so after the usual two hours the release would be offered and fail
// again. Another indexer's copy of the name may be fine, so the file must be
// this upload's own. A season pack is only hidden briefly: its other episodes
// may be fine too.
func (u *usenetService) hideCorruptedUpload(id, raw string, info choiceInfo) bool {
	prepared, ok := preparedPath(raw)
	if !ok || info.seasonPack || !u.ownFile(id, prepared, info) || u.recordedHealth(context.Background(), prepared) != "corrupted" {
		return false
	}
	u.markReleaseDead(info.healthKey, info.indexer, info.title)
	return true
}

// ownFile reports whether prepared is known to come from exactly this upload:
// it was measured there, or this choice's own preparation returned it.
func (u *usenetService) ownFile(id, prepared string, info choiceInfo) bool {
	if info.measured && measuredUpload(info.measuredPath, prepared, info.seasonPack) {
		return true
	}
	u.mu.Lock()
	record := u.streams[id]
	u.mu.Unlock()
	if record == nil {
		// Finished records leave memory; a restart empties it.
		var saved preparedStream
		if !releaseIDPattern.MatchString(id) {
			return false
		}
		data, err := os.ReadFile(u.recordPath(id))
		return err == nil && json.Unmarshal(data, &saved) == nil && saved.Own && saved.URL == prepared
	}
	select {
	case <-record.done:
		return record.Own && record.URL == prepared
	default:
		return false
	}
}

// checkPreparedHealthy verifies that a prepared file about to be reused in a
// stream list has not been marked degraded or corrupted by AltMount. Results
// are memoized per path in checked so duplicate indexers share one lookup.
func (u *usenetService) checkPreparedHealthy(ctx context.Context, raw string, info choiceInfo, checked map[string]bool) bool {
	prepared, ok := preparedPath(raw)
	if !ok {
		return false
	}
	if unhealthy, seen := checked[prepared]; seen {
		return !unhealthy
	}
	unhealthy := u.sourceUnhealthy(ctx, prepared)
	if checked != nil {
		checked[prepared] = unhealthy
	}
	if unhealthy {
		logf("Evicting unhealthy prepared release %s before listing", info.title)
		u.evictPreparedByPath(prepared)
		if !info.seasonPack {
			u.evictPrepared(info.title)
		}
		return false
	}
	return true
}
