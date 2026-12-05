package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type releaseFact struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
	State  string   `json:"state"`
}
type usenetRelease struct {
	ID      string        `json:"id"`
	Title   string        `json:"title"`
	Indexer string        `json:"indexer"`
	Facts   []releaseFact `json:"facts"`
	Sources int           `json:"-"`
}
type usenetResults struct {
	Releases  []usenetRelease  `json:"releases"`
	Providers []sourceProvider `json:"providers"`
}
type preparedStream struct {
	URL             string            `json:"url,omitempty"`
	Error           string            `json:"error,omitempty"`
	At              time.Time         `json:"at"`
	Target          *target           `json:"target,omitempty"`
	Choice          *storedChoiceInfo `json:"choice,omitempty"`
	FallbackAttempt string            `json:"fallback_attempt,omitempty"`
	FallbackSafe    bool              `json:"fallback_safe,omitempty"`
	done            chan struct{}
}
type choiceInfo struct {
	media        string
	indexer      string
	title        string
	displayTitle string
	evidence     string
	size         int64
	healthKey    string
	year         int
	target       target
	seasonPack   bool
	danishAudio  bool
	// rank is the 1-based position of the card in the last stream list that
	// showed this release (0 = not shown). The automatic fallback after a dead
	// release follows the same order the viewer saw.
	rank   int
	seenAt time.Time
}

// maxChoices bounds the remembered release choices. When it is reached the
// oldest quarter is forgotten, so a viewer who is picking from an open stream
// list right now never loses their choice.
const maxChoices = 5000

func (u *usenetService) capChoicesLocked() {
	if u.choices == nil {
		u.choices = map[string]choiceInfo{}
		return
	}
	if len(u.choices) < maxChoices {
		return
	}
	type aged struct {
		id string
		at time.Time
	}
	all := make([]aged, 0, len(u.choices))
	for id, info := range u.choices {
		all = append(all, aged{id, info.seenAt})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, entry := range all[:len(all)/4] {
		delete(u.choices, entry.id)
	}
}

type usenetService struct {
	a              *addon
	pre            prewarmState
	mu             sync.Mutex
	streams        map[string]*preparedStream
	choices        map[string]choiceInfo
	preparedTitles map[string]string
	preparedSizes  map[string]int64 // real file size by prepared path
	sizing         map[string]bool  // prepared paths being measured
	healthPath     string
	blocked        map[string]time.Time
	dead           map[string]time.Time
	probed         map[string]time.Time
	inflight       map[string]bool
	// incomplete holds targets (kind:id) whose last Media Manager search had
	// a provider still loading, e.g. OldBoys; their lists are cached briefly.
	incomplete map[string]bool
	client     *http.Client
	reports    map[target]sourceReport
	history    watchHistory
}
type streamEntry struct {
	release        usenetRelease
	ready          bool
	verified       bool
	size           int64
	completeSeries bool
}

const (
	healthVersion     = 3
	maxUsenetStreams  = 24
	blockedReleaseTTL = 2 * time.Hour
	// Missing Usenet articles do not come back, so a release AltMount could
	// not assemble stays hidden far longer than a transient failure.
	deadReleaseTTL   = 7 * 24 * time.Hour
	probedReleaseTTL = 6 * time.Hour
)

var preparedSuffix = regexp.MustCompile(`(?i)\.mm-[0-9a-f]+$`)
var titleNoise = regexp.MustCompile(`[^a-z0-9]+`)
var camTag = regexp.MustCompile(`(?i)(^|[.\s_-])(cam|camrip|ts|telesync|tele-sync|hdcam|hdts)([.\s_-]|$)`)
var hdrTag = regexp.MustCompile(`(?i)(^|[.\s_-])hdr(10\+?|10plus)?([.\s_-]|$)`)
var dolbyVisionTag = regexp.MustCompile(`(?i)(^|[.\s_-])(dv|dovi)([.\s_-]|$)|dolby[\s.]*vision`)
var hlgTag = regexp.MustCompile(`(?i)(^|[.\s_-])hlg([.\s_-]|$)`)
var webTag = regexp.MustCompile(`(?i)(^|[.\s_-])web([.\s_-]|$)`)
var multiSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]*-[.\s_-]*(?:S)?[0-9]{1,3}(?:[.\s_-]|$)`)

func normalizeReleaseTitle(value string) string {
	return titleNoise.ReplaceAllString(strings.ToLower(value), "")
}
func releaseTitleFromURL(raw string) string {
	prepared, ok := preparedPath(raw)
	if !ok {
		return ""
	}
	cleaned := strings.TrimPrefix(prepared, "/")
	return preparedSuffix.ReplaceAllString(path.Base(path.Dir(cleaned)), "")
}
func danishSubtitleEvidence(label string) bool {
	return strings.Contains(label, "Indexer reported") || strings.Contains(label, "Verified")
}
func subtitleEvidenceRank(label string) int {
	switch {
	case strings.Contains(label, "Indexer reported") || strings.Contains(label, "Verified"):
		return 3
	case strings.Contains(label, "Release tag"):
		return 2
	case strings.Contains(label, "Conflicting"):
		return 0
	default:
		return 1
	}
}
func (u *usenetService) loadPreparedTitles() {
	entries, err := os.ReadDir(u.a.cfg.UsenetStateDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(u.a.cfg.UsenetStateDir, entry.Name()))
		if err != nil {
			continue
		}
		var p preparedStream
		if json.Unmarshal(raw, &p) != nil || p.URL == "" {
			continue
		}
		prepared, ok := preparedPath(p.URL)
		if !ok {
			continue
		}
		if prepared != p.URL {
			// Rewrite state from before Media Manager prepared streams, so
			// AltMount's download key does not stay on disk.
			p.URL = prepared
			if scrubbed, err := json.Marshal(p); err == nil {
				target := filepath.Join(u.a.cfg.UsenetStateDir, entry.Name())
				if os.WriteFile(target+".tmp", scrubbed, 0600) == nil {
					_ = os.Rename(target+".tmp", target)
				}
			}
		}
		// Expired per-choice records are pruned from disk on startup.
		nameID := strings.TrimSuffix(entry.Name(), ".json")
		if p.Error != "" || time.Since(p.At) > 24*time.Hour {
			if releaseIDPattern.MatchString(nameID) {
				_ = os.Remove(filepath.Join(u.a.cfg.UsenetStateDir, entry.Name()))
			}
			continue
		}
		if title := releaseTitleFromURL(p.URL); title != "" && !isSeasonPack(title) {
			u.preparedTitles[normalizeReleaseTitle(title)] = p.URL
		}
	}
}
func (u *usenetService) rememberChoice(release usenetRelease, t target, displayTitle string, year int) {
	size, _ := strconv.ParseInt(release.value("size"), 10, 64)
	u.mu.Lock()
	u.capChoicesLocked()
	u.choices[release.ID] = choiceInfo{seenAt: time.Now(), media: t.Kind + ":" + t.IMDb, indexer: release.Indexer, title: release.Title, displayTitle: displayTitle, evidence: release.subtitleLabel(), size: size, healthKey: releaseHealthKey(release), year: year, target: t, seasonPack: isSeasonPack(release.Title), danishAudio: hasDanishAudio(release)}
	info := u.choices[release.ID]
	u.mu.Unlock()
	var raw string
	var ready bool
	if info.seasonPack {
		raw, ready = u.packedEpisode(info)
	} else {
		raw, ready = u.preparedFor(info.title)
	}
	if ready && releaseIDPattern.MatchString(release.ID) && u.validPrepared(raw) {
		if err := u.persistReadyChoice(release.ID, raw, t, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
}
func healthKey(indexer, title, size, group string) string {
	return normalizeReleaseTitle(strings.TrimSuffix(indexer, "{DK}")) + "|" + normalizeReleaseTitle(title) + "|" + size + "|" + normalizeReleaseTitle(group)
}

func releaseHealthKey(release usenetRelease) string {
	return healthKey(release.Indexer, release.Title, release.value("size"), release.value("group"))
}
func (u *usenetService) loadHealth() {
	u.healthPath = filepath.Join(u.a.cfg.UsenetStateDir, "release-health.json")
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
				if strings.Count(key, "|") >= 3 && time.Since(at) < blockedReleaseTTL {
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
func (u *usenetService) saveHealthLocked() {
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
	payload, err := json.Marshal(struct {
		Version int                  `json:"version"`
		Blocked map[string]time.Time `json:"blocked"`
		Dead    map[string]time.Time `json:"dead"`
		Probed  map[string]time.Time `json:"probed"`
	}{healthVersion, u.blocked, u.dead, u.probed})
	if err != nil {
		return
	}
	if os.MkdirAll(u.a.cfg.UsenetStateDir, 0700) != nil {
		return
	}
	temp := u.healthPath + ".tmp"
	if os.WriteFile(temp, payload, 0600) == nil {
		_ = os.Rename(temp, u.healthPath)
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
	u.mu.Lock()
	u.dead[key] = time.Now()
	delete(u.probed, key)
	u.saveHealthLocked()
	u.mu.Unlock()
	if u.a != nil {
		u.a.invalidateStreams()
	}
	logf("Hiding dead release %s from %s for %s", title, indexer, deadReleaseTTL)
}
func (u *usenetService) clearDead(key string) {
	if key == "" {
		return
	}
	u.mu.Lock()
	if _, ok := u.dead[key]; ok {
		delete(u.dead, key)
		u.saveHealthLocked()
	}
	u.mu.Unlock()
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
	case errors.Is(err, errDeadRelease):
		u.markReleaseDead(info.healthKey, info.indexer, info.title)
	case blockablePrepareError(err):
		u.blockRelease(info.healthKey, info.indexer, info.title)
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
	u.mu.Lock()
	u.blocked[key] = time.Now()
	delete(u.probed, key)
	u.saveHealthLocked()
	u.mu.Unlock()
	if u.a != nil {
		u.a.invalidateStreams()
	}
	logf("Hiding unavailable release %s from %s", title, indexer)
}
func (u *usenetService) markReleaseHealthy(key string) {
	if key == "" {
		return
	}
	u.mu.Lock()
	delete(u.blocked, key)
	u.probed[key] = time.Now()
	u.saveHealthLocked()
	u.mu.Unlock()
}

// errDeadRelease marks a release whose articles are gone from Usenet
// (Media Manager answers 422); retrying the same NZB cannot succeed.
var errDeadRelease = errors.New("dele af filen mangler på Usenet")

func blockablePrepareError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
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
func (u *usenetService) rememberPrepared(raw, title string) {
	if title == "" {
		title = releaseTitleFromURL(raw)
	}
	if title == "" || isSeasonPack(title) {
		return
	}
	u.mu.Lock()
	u.preparedTitles[normalizeReleaseTitle(title)] = raw
	u.mu.Unlock()
}

func (u *usenetService) evictPrepared(title string) {
	if title == "" {
		return
	}
	u.mu.Lock()
	delete(u.preparedTitles, normalizeReleaseTitle(title))
	u.mu.Unlock()
}
func (u *usenetService) choice(id string) choiceInfo {
	u.mu.Lock()
	info := u.choices[id]
	u.mu.Unlock()
	if info.target.Kind == "" && releaseIDPattern.MatchString(id) {
		var saved preparedStream
		if raw, err := os.ReadFile(u.recordPath(id)); err == nil && json.Unmarshal(raw, &saved) == nil && saved.Target != nil {
			if saved.Choice != nil {
				info = saved.Choice.choice(*saved.Target)
			}
			info.target = *saved.Target
			info.media = info.target.Kind + ":" + info.target.IMDb
		}
	}
	return info
}
func (u *usenetService) preparedFor(title string) (string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	raw, ok := u.preparedTitles[normalizeReleaseTitle(title)]
	return raw, ok
}

// fallback returns an already prepared release for the same media when the
// selected NZB cannot be retrieved. It never substitutes a release without
// explicit Danish subtitle evidence.
func (u *usenetService) fallback(id string) (string, choiceInfo, bool) {
	u.mu.Lock()
	failed, ok := u.choices[id]
	if !ok || !danishSubtitleEvidence(failed.evidence) {
		u.mu.Unlock()
		return "", choiceInfo{}, false
	}
	type candidateEntry struct {
		raw  string
		info choiceInfo
	}
	var candidates []candidateEntry
	for otherID, candidate := range u.choices {
		if otherID == id || !samePlaybackTarget(failed, candidate) || !danishSubtitleEvidence(candidate.evidence) || u.blockedLocked(candidate.healthKey) {
			continue
		}
		if candidate.seasonPack {
			candidates = append(candidates, candidateEntry{info: candidate})
			continue
		}
		if raw, ok := u.preparedTitles[normalizeReleaseTitle(candidate.title)]; ok {
			candidates = append(candidates, candidateEntry{raw: raw, info: candidate})
		}
	}
	u.mu.Unlock()
	best := ""
	bestSize := int64(0)
	var bestInfo choiceInfo
	for _, entry := range candidates {
		raw := entry.raw
		if entry.info.seasonPack {
			var ok bool
			raw, ok = u.packedEpisode(entry.info)
			if !ok {
				continue
			}
		}
		if best == "" || entry.info.size > 0 && (bestSize == 0 || entry.info.size < bestSize) {
			best, bestSize = raw, entry.info.size
			bestInfo = entry.info
		}
	}
	return best, bestInfo, best != ""
}

// mediaManagerTransport is how requests reach Media Manager: in-process inside
// Media Manager, over the network otherwise (nil = the default transport).
func mediaManagerTransport(a *addon) http.RoundTripper {
	if a.mm != nil && a.mm.client != nil {
		return a.mm.client.Transport
	}
	return nil
}

func newUsenet(a *addon) *usenetService {
	if !a.cfg.UsenetEnabled {
		return nil
	}
	u := &usenetService{a: a, streams: map[string]*preparedStream{}, choices: map[string]choiceInfo{}, preparedTitles: map[string]string{}, preparedSizes: map[string]int64{}, sizing: map[string]bool{}, blocked: map[string]time.Time{}, dead: map[string]time.Time{}, probed: map[string]time.Time{}, inflight: map[string]bool{}, client: &http.Client{Timeout: 130 * time.Second, Transport: mediaManagerTransport(a), CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
	u.loadPreparedTitles()
	u.loadHealth()
	u.loadWatchHistory()
	return u
}
func (u *usenetService) noteCompleteness(t target, providers []sourceProvider) {
	incomplete := false
	for _, provider := range providers {
		incomplete = incomplete || provider.State == "deferred"
	}
	key := t.Kind + ":" + t.stremioID()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.incomplete == nil || len(u.incomplete) >= 4096 {
		u.incomplete = map[string]bool{}
	}
	if incomplete {
		u.incomplete[key] = true
	} else {
		delete(u.incomplete, key)
	}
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

func (u *usenetService) search(ctx context.Context, t target) ([]map[string]any, error) {
	tmdbID, tmdbOnly := t.tmdbID()
	var title string
	var year int
	var ok bool
	event, isEvent := ufcEvent{}, ufcIDPattern.MatchString(t.IMDb)
	if isEvent {
		if event, ok = u.a.ufcEventByID(ctx, t.IMDb); !ok {
			return nil, errors.New("unknown UFC card")
		}
		// Wikipedia's name: Media Manager finds a Fight Night by its
		// fighters, which most uploads carry, not only by its number.
		title, year = event.Name, event.year()
	}
	fight, isFight := boxingFight{}, boxingIDPattern.MatchString(t.IMDb)
	if isFight {
		if fight, ok = u.a.boxingFightByID(t.IMDb); !ok {
			return nil, errors.New("unknown boxing fight")
		}
		title = fight.Name
		year, _ = strconv.Atoi(fight.Date[:4])
	}
	show, isShow := wrestlingWikiEvent{}, wrestlingIDPattern.MatchString(t.IMDb)
	if isShow {
		if show, ok = u.a.wrestlingEventByID(ctx, t.IMDb); !ok {
			return nil, errors.New("unknown wrestling event")
		}
		// Wikipedia's name with the brand: uploads are named
		// WWE.WrestleMania.42.Night.One.2026 or AEW.Revolution.2026.PPV.
		// Uploads spell "&" out: WWE.NXT.Stand.and.Deliver.2026.04.04.
		title = strings.ReplaceAll(show.Name, " & ", " and ")
		year, _ = strconv.Atoi(show.Date[:4])
	}
	if tmdbOnly {
		meta, err := u.a.tmdb.TMDBMeta(ctx, t.Kind, tmdbID)
		if err != nil {
			return nil, err
		}
		title, year, ok = meta.Name, meta.FirstYear(), true
	}
	// TMDB comes before the catalog snapshot: the snapshot holds the English
	// display name ("Seaside Hotel"), while uploads of Nordic titles use the
	// original name (Badehotellet) that searchName picks. Lookups are cached
	// for a day, so this is at most one TMDB request per title.
	if !ok && u.a.tmdb != nil {
		if meta, err := u.a.tmdb.Meta(ctx, t.Kind, t.IMDb); err == nil {
			title, year, ok = meta.Name, meta.FirstYear(), true
		}
	}
	if !ok {
		title, year, ok = u.a.snapshotMeta(t.Kind, t.IMDb)
	}
	if !ok {
		meta, err := u.a.cinemeta.Meta(ctx, t.Kind, t.IMDb)
		if err != nil {
			return nil, err
		}
		title, year = meta.Name, meta.FirstYear()
	}
	var result usenetResults
	in := map[string]any{"kind": t.Kind, "imdb_id": t.IMDb, "title": title, "year": year, "season": t.Season, "episode": t.Episode}
	if isEvent || isFight || isShow {
		delete(in, "imdb_id")
		delete(in, "season")
		delete(in, "episode")
		in["event_id"] = t.IMDb
		if isFight {
			// Media Manager finds a fight by its fighters and date.
			in["event_id"] = boxingIDPrefix + fight.Date
		}
		if isShow {
			// Two events on one day share the day's event_id.
			in["event_id"] = wrestlingSearchEventID(t.IMDb)
		}
	} else if tmdbOnly {
		// Media Manager searches a title without an IMDb link by TMDB id.
		delete(in, "imdb_id")
		in["tmdb_id"] = tmdbID
	} else if t.Kind == "series" {
		// SmackDown and Raw are uploaded by air date, not episode number.
		// TMDB calls Raw just "Raw"; the title page (IMDb's name, usually
		// already cached because the app opened it) says "WWE Monday Night RAW".
		if name, aired := u.a.episodeAiredAt(ctx, t, wrestlingTitle.MatchString(strings.TrimSpace(title))); aired != "" {
			if !wrestlingTitle.MatchString(strings.TrimSpace(title)) {
				in["title"] = name
			}
			in["aired_at"] = aired
		}
	}
	if err := u.a.mm.do(ctx, "POST", "/api/v1/streaming/search", in, &result); err != nil {
		return nil, err
	}
	usable := make([]usenetRelease, 0, len(result.Releases))
	for _, release := range result.Releases {
		key := releaseHealthKey(release)
		if u.isBlocked(key) {
			continue
		}
		u.rememberChoice(release, t, title, year)
		usable = append(usable, release)
	}
	u.rememberSourceReport(t, title, result, usable)
	u.noteCompleteness(t, result.Providers)
	entries := make([]streamEntry, 0, len(usable))
	for _, release := range usable {
		key := releaseHealthKey(release)
		if u.isBlocked(key) {
			continue
		}
		size, _ := strconv.ParseInt(release.value("size"), 10, 64)
		ready := false
		if isSeasonPack(release.Title) {
			_, ready = u.packedEpisode(choiceInfo{title: release.Title, target: t, seasonPack: true})
		} else {
			ready = u.isPrepared(release.Title)
		}
		verified := u.recentlyProbed(key)
		entries = append(entries, streamEntry{release: release, ready: ready, verified: verified, size: size, completeSeries: multiSeasonTag.MatchString(release.Title)})
	}
	// The same file is often on several indexers: show it once, from the
	// copy with the best Danish subtitle evidence and the most metadata.
	groups := map[string][]streamEntry{}
	order := []string{}
	for _, entry := range entries {
		key := normalizeReleaseTitle(entry.release.Title)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], entry)
	}
	entries = entries[:0]
	for _, key := range order {
		group := groups[key]
		groupReady, groupVerified := false, false
		for _, entry := range group {
			groupReady = groupReady || entry.ready
			groupVerified = groupVerified || entry.verified
		}
		candidates := group
		if !groupReady && groupVerified {
			verified := group[:0]
			for _, entry := range group {
				if entry.verified {
					verified = append(verified, entry)
				}
			}
			candidates = verified
		}
		best := candidates[0]
		bestRank := subtitleEvidenceRank(best.release.subtitleLabel())
		bestMeta := metadataScore(best.release)
		for _, entry := range candidates[1:] {
			rank := subtitleEvidenceRank(entry.release.subtitleLabel())
			meta := metadataScore(entry.release)
			better := rank > bestRank ||
				rank == bestRank && meta > bestMeta ||
				rank == bestRank && meta == bestMeta && entry.size > 0 && (best.size == 0 || entry.size < best.size)
			if better {
				best, bestRank, bestMeta = entry, rank, meta
			}
		}
		best.ready, best.verified = groupReady, groupVerified
		best.completeSeries = multiSeasonTag.MatchString(best.release.Title)
		best.release = mergeQualityFacts(best.release, group)
		best.release.Sources = len(group)
		entries = append(entries, best)
	}
	entries = mergeSameFiles(entries)
	// Kids prefer Danish speech before quality and before applying the limit.
	// Main keeps its existing quality ordering.
	less := func(i, j int) bool {
		if u.a.cfg.KidsMode {
			di, dj := hasDanishAudio(entries[i].release), hasDanishAudio(entries[j].release)
			if di != dj {
				return di
			}
		}
		if u.a.cfg.ReadyFirst && entries[i].ready != entries[j].ready {
			return entries[i].ready
		}
		// A complete-series collection is valid, but an episode stream should
		// prefer a season pack or single episode. Keep complete collections
		// available at the bottom so they can still be tried.
		if entries[i].completeSeries != entries[j].completeSeries {
			return !entries[i].completeSeries
		}
		// A fight night's main card before its prelims and early prelims.
		if pi, pj := fightPart(entries[i].release.Title), fightPart(entries[j].release.Title); pi != pj {
			return pi < pj
		}
		// Quality first: resolution, source, HDR, audio and bitrate/size.
		if cmp := compareQuality(qualityOrder(entries[i].release), qualityOrder(entries[j].release)); cmp != 0 {
			return cmp > 0
		}
		// For equal quality, prefer a prepared/verified copy, then Danish
		// evidence, then the larger file.
		if entries[i].ready != entries[j].ready {
			return entries[i].ready
		}
		if entries[i].verified != entries[j].verified {
			return entries[i].verified
		}
		ri := subtitleEvidenceRank(entries[i].release.subtitleLabel())
		rj := subtitleEvidenceRank(entries[j].release.subtitleLabel())
		if ri != rj {
			return ri > rj
		}
		return entries[i].size > entries[j].size
	}
	sort.SliceStable(entries, less)
	// One card per file. The same file from other indexers stays registered
	// (rememberChoice above) as the playback fallback, see alternateChoice.
	entries, roles := highlight(entries, u.a.cfg.KidsMode, u.a.cfg.ReadyFirst, t.Kind)
	u.rememberRanks(entries)
	streams := make([]map[string]any, 0, len(entries))
	for i, entry := range entries {
		streams = append(streams, u.releaseStream(entry.release, roles[i]))
	}
	streams = trimCards(streams, entries, roles, maxUsenetStreams)
	return streams, nil
}

// rememberRanks stores the order the viewer sees, for the automatic fallback.
func (u *usenetService) rememberRanks(entries []streamEntry) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, entry := range entries {
		if info, ok := u.choices[entry.release.ID]; ok {
			info.rank = i + 1
			u.choices[entry.release.ID] = info
		}
	}
}
func (u *usenetService) recordPath(id string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, id+".json")
}
func (u *usenetService) save(id string, p *preparedStream) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
		return err
	}
	filename := u.recordPath(id)
	if err = os.WriteFile(filename+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(filename+".tmp", filename)
}
func (u *usenetService) prepare(ctx context.Context, id string) (string, error) {
	// UUIDs are the only accepted identifiers; never use request paths as filenames.
	if !releaseIDPattern.MatchString(id) {
		return "", errors.New("invalid release choice")
	}
	u.dropStalePrepared(id)
	u.mu.Lock()
	for key, cached := range u.streams {
		if time.Since(cached.At) > 24*time.Hour {
			select {
			case <-cached.done:
				delete(u.streams, key)
			default:
			}
		}
	}
	p, ok := u.streams[id]
	if !ok {
		p = &preparedStream{At: time.Now(), done: make(chan struct{})}
		if info := u.choices[id]; info.target.Kind != "" {
			selected := info.target
			p.Target = &selected
			p.Choice = storeChoice(info)
		}
		if raw, e := os.ReadFile(u.recordPath(id)); e == nil {
			if json.Unmarshal(raw, p) != nil {
				u.mu.Unlock()
				return "", errors.New("could not read preparation state")
			}
			if p.URL == "" && p.Error == "" {
				p.Error = "Preparation was interrupted. Refresh releases before retrying."
			}
			close(p.done)
		} else {
			if !os.IsNotExist(e) {
				u.mu.Unlock()
				return "", errors.New("could not read preparation state")
			}
			if len(u.streams) >= 1024 {
				u.mu.Unlock()
				return "", errors.New("For mange klargøringer på én gang. Prøv igen om lidt.")
			}
			// Persist intent before any grab/upload: an interrupted attempt is not
			// blindly repeated after addon restart.
			if e := u.save(id, p); e != nil {
				u.mu.Unlock()
				return "", errors.New("could not persist preparation intent")
			}
			go func() {
				work, cancel := context.WithTimeout(context.Background(), 125*time.Second)
				defer cancel()
				play, e := u.prepareUpstream(work, id)
				u.recordPrepareOutcome(id, e)
				u.mu.Lock()
				defer u.mu.Unlock()
				p.URL = play
				if e != nil {
					p.Error = e.Error()
					p.FallbackSafe = safePreparationFailure(e)
				}
				if e = u.save(id, p); e != nil {
					p.URL = ""
					p.Error = "Could not persist stream state"
				}
				close(p.done)
			}()
		}
		u.streams[id] = p
	}
	u.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.done:
	}
	if p.Error != "" {
		return "", &prepareFailure{message: p.Error, safe: p.FallbackSafe}
	}
	if time.Since(p.At) > 24*time.Hour {
		return "", errors.New("Kilden er udløbet. Åbn listen med kilder igen.")
	}
	return p.URL, nil
}

// stalePreparedAge is how old a finished preparation must be before a file
// missing from the mount counts as cleaned up rather than not yet visible.
const stalePreparedAge = 2 * time.Minute

// dropStalePrepared forgets a finished preparation whose file AltMount has
// since removed, so pressing the same card again prepares the release again
// instead of answering with the vanished file for up to 24 hours.
func (u *usenetService) dropStalePrepared(id string) {
	u.mu.Lock()
	p := u.streams[id]
	u.mu.Unlock()
	if p == nil {
		raw, err := os.ReadFile(u.recordPath(id))
		if err != nil {
			return
		}
		var saved preparedStream
		if json.Unmarshal(raw, &saved) != nil {
			return
		}
		p = &saved
	} else {
		select {
		case <-p.done:
		default:
			return
		}
	}
	if p.URL == "" || p.Error != "" || time.Since(p.At) < stalePreparedAge || u.validPrepared(p.URL) {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if current := u.streams[id]; current != nil && current.URL != p.URL {
		return
	}
	delete(u.streams, id)
	_ = os.Remove(u.recordPath(id))
	logf("prepared file for %s is gone from the mount; preparing it again", id)
}

// prepareUpstream asks Media Manager to prepare the chosen release. Media
// Manager fetches the NZB and submits it to AltMount; the answer is only the
// prepared file's path on the read-only AltMount mount.
func (u *usenetService) prepareUpstream(ctx context.Context, id string) (string, error) {
	request, _ := http.NewRequestWithContext(ctx, "POST", u.a.cfg.MMBaseURL+"/api/v1/streaming/releases/"+id+"/prepare", nil)
	request.Header.Set("Authorization", "Bearer "+u.a.cfg.MMOwnerToken)
	response, err := u.client.Do(request)
	if err != nil {
		return "", errors.New("Klargøringen blev afbrudt. Åbn listen med kilder igen og prøv igen.")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusServiceUnavailable:
		if mmErrorCode(response) == "streaming_retrieval_unavailable" {
			return "", &prepareFailure{message: "Indexeren kunne ikke levere udgivelsen. Vælg en anden kilde.", safe: true}
		}
		return "", errors.New("Media Manager kan ikke klargøre lige nu; klargøringen blev afbrudt.")
	case http.StatusGone:
		return "", errors.New("Valget er udløbet. Åbn listen med kilder igen.")
	case http.StatusUnprocessableEntity:
		return "", fmt.Errorf("Udgivelsen kan ikke afspilles: %w", errDeadRelease)
	case http.StatusGatewayTimeout:
		return "", errors.New("Klargøringen blev ikke færdig i tide. Vælg en anden kilde.")
	default:
		return "", errors.New("Udgivelsen kunne ikke klargøres. Vælg en anden kilde.")
	}
	var result struct {
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil {
		return "", errors.New("Media Manager svarede uventet. Prøv igen.")
	}
	prepared, ok := preparedPath(result.Data.Path)
	if !ok || !strings.HasPrefix(result.Data.Path, "/") || !u.validPreparedSyntax(prepared) {
		return "", errors.New("Media Manager svarede med en ukendt filsti. Prøv igen.")
	}
	return prepared, nil
}

// mmErrorCode reads Media Manager's stable error code without consuming more
// than a small error body.
func mmErrorCode(response *http.Response) string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope)
	return envelope.Error.Code
}
func (a *addon) usenetPlay(w http.ResponseWriter, r *http.Request) {
	if a.usenet == nil {
		http.NotFound(w, r)
		return
	}
	if !releaseIDPattern.MatchString(r.PathValue("release")) {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("release")
	info := a.usenet.choice(id)
	selectedInfo := info
	if !a.kidsAllowed(info.target) {
		http.NotFound(w, r)
		return
	}
	if r.Method == "HEAD" {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		return
	}
	prepared := false
	var prepErr error
	var raw string
	reused := false
	if info.seasonPack {
		raw, reused = a.usenet.packedEpisode(info)
	} else {
		raw, reused = a.usenet.preparedFor(info.title)
		if reused && !a.usenet.validPrepared(raw) {
			// AltMount cleaned up the previously prepared file; evict the
			// stale cache entry and re-prepare cleanly instead of returning 503.
			a.usenet.evictPrepared(info.title)
			raw, reused = "", false
		}
	}
	if !reused {
		raw, prepErr = a.usenet.prepare(r.Context(), id)
		if prepErr == nil {
			prepared = true
			if info.seasonPack {
				a.usenet.rememberPack(info, raw)
			}
		} else if fallback, actual, ok := a.usenet.tryFallback(r.Context(), id, prepErr); ok {
			logf("Usenet release unavailable; using exact-target fallback from %s", actual.indexer)
			raw, info = fallback, actual
			prepared = true
		} else {
			if blockablePrepareError(prepErr) {
				a.usenet.blockRelease(info.healthKey, info.indexer, info.title)
			}
			http.Error(w, prepErr.Error(), http.StatusServiceUnavailable)
			return
		}
	}
	if !reused {
		if prepErr == nil {
			a.usenet.markReleaseHealthy(info.healthKey)
		} else if blockablePrepareError(prepErr) {
			a.usenet.blockRelease(selectedInfo.healthKey, selectedInfo.indexer, selectedInfo.title)
		}
	}
	prepareOnly := r.Header.Get(prepareOnlyHeader) == "1"
	if !prepareOnly {
		a.usenet.recordPlayback(info)
	}
	if !a.usenet.validPreparedSyntax(raw) {
		http.Error(w, "Kilden kan ikke afspilles lige nu. Vælg en anden kilde.", http.StatusServiceUnavailable)
		return
	}
	if prepared && !info.seasonPack {
		a.usenet.rememberPrepared(raw, info.title)
	}
	if prepareOnly {
		// A client (the Kodi add-on) prepares before its player starts. That
		// is not a playback yet, so nothing is recorded and nothing is sent.
		if !a.preparedReadable(r.Context(), raw) {
			http.Error(w, preparedUnreadable, http.StatusBadGateway)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The prepared file is read straight from the read-only AltMount mount;
	// this addon has no AltMount credential to stream it any other way.
	if !a.servePreparedFromMount(w, r, raw) {
		http.Error(w, preparedUnreadable, http.StatusBadGateway)
	}
}

// prepareOnlyHeader asks GET /usenet/{release} to prepare the release and
// answer 204 without recording a playback or sending the file.
const prepareOnlyHeader = "X-MM-Prepare"

const preparedUnreadable = "Stream is not readable on the AltMount mount yet. Try again shortly."
