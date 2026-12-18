package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	URL              string            `json:"url,omitempty"`
	Error            string            `json:"error,omitempty"`
	At               time.Time         `json:"at"`
	Target           *target           `json:"target,omitempty"`
	Choice           *storedChoiceInfo `json:"choice,omitempty"`
	FallbackAttempt  string            `json:"fallback_attempt,omitempty"`
	FallbackConsumed bool              `json:"fallback_consumed,omitempty"`
	FallbackSafe     bool              `json:"fallback_safe,omitempty"`
	// FallbackUnconfirmed is true only while this process knows the atomic
	// rename of a fallback reservation reached disk without a confirmed
	// directory sync. It is never serialized; a retry confirms the record
	// before the reserved provider may be used for retrieval.
	FallbackUnconfirmed bool `json:"-"`
	SkipBlock           bool `json:"skip_block,omitempty"`
	done                chan struct{}
}
type choiceInfo struct {
	resolution   string // canonical resolution, measured facts before title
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
	measured     bool
	// measuredPath is the file the measurement was read from.
	measuredPath string
	// needsDolbyVision: measured Dolby Vision without an HDR10 fallback.
	needsDolbyVision bool
	// rank is the 1-based position of the card in the last stream list that
	// showed this release (0 = not shown). The automatic fallback after a dead
	// release follows the same order the viewer saw.
	rank   int
	listID string // first random choice token of this TV search
	seenAt time.Time
	// background: only a background search (pre-measuring) listed it.
	background bool
	// audio and subtitles are the measured languages, when measured.
	audio, subtitles []string
	// preferredPack: a season pack that goes before single episodes
	// (preferredPack, from all the release's facts).
	preferredPack bool
}

type recordEpochState struct {
	generation uint64
	readers    int
}

type recordReadToken struct {
	state *recordEpochState
	epoch uint64
}

type usenetService struct {
	a               *addon
	pre             prewarmState
	measures        measureState
	premeasured     premeasureStore
	reserve         premeasureReserve
	limited         map[string]providerLimit
	mu              sync.Mutex
	streams         map[string]*preparedStream
	fallbackPending map[string]chan struct{}
	recordRemoving  map[string]chan struct{}
	recordEpochs    map[string]*recordEpochState
	choices         map[string]choiceInfo
	preparedTitles  map[string]string
	preparedSizes   map[string]int64  // real file size by prepared path
	sizing          map[string]uint64 // in-flight measurement token by prepared path
	sizeToken       uint64            // next measurement token
	healthPath      string
	healthBackend   ReleaseHealthBackend
	healthWriter    *healthPersistQueue
	// The state-file writers below serialize snapshots captured under mu and
	// perform JSON encoding and disk I/O after mu is released.
	healthFileWriter   orderedFileWriter
	healthFileVersion  uint64
	healthRetrier      snapshotRetrier
	historyFileWriter  orderedFileWriter
	historyFileVersion uint64
	historyRetrier     snapshotRetrier
	recordFileWriter   orderedKeyedFileWriter
	recordFileVersion  uint64
	blocked            map[string]time.Time
	dead               map[string]time.Time
	probed             map[string]time.Time
	inflight           map[string]bool
	// incomplete holds targets (kind:id) whose last Media Manager search had
	// a provider still loading, e.g. OldBoys; their lists are cached briefly.
	incomplete map[string]bool
	client     *http.Client
	reports    map[target]sourceReport
	history    watchHistory
	lastPrune  time.Time
	rawMu      sync.Mutex
	rawCache   map[string]rawSearchEntry
	// exploreLeft is how many uploads without a Danish hint tonight's
	// premeasure run may still measure (premeasure_explore.go).
	exploreLeft atomic.Int32
	// exploreGroups holds the release groups with a good measured
	// Danish-audio record for this night's premeasure run.
	exploreGroups      map[string]bool
	exploreReliability map[string]int
	rawLoads           map[string]*rawSearchLoad
}
type streamEntry struct {
	release        usenetRelease
	ready          bool
	verified       bool
	size           int64
	completeSeries bool
	groupRank      int
}

const (
	healthVersion     = 3
	maxUsenetStreams  = 8
	blockedReleaseTTL = 2 * time.Hour
	// Missing Usenet articles do not come back, so a release AltMount could
	// not assemble stays hidden far longer than a transient failure.
	deadReleaseTTL   = 7 * 24 * time.Hour
	probedReleaseTTL = 6 * time.Hour
)

var preparedSuffix = regexp.MustCompile(`(?i)\.mm-[0-9a-f]+$`)
var camTag = regexp.MustCompile(`(?i)(^|[.\s_-])(cam|camrip|ts|telesync|tele-sync|hdcam|hdts)([.\s_-]|$)`)
var hdrTag = regexp.MustCompile(`(?i)(^|[.\s_-])hdr(10\+?|10plus)?([.\s_-]|$)`)
var dolbyVisionTag = regexp.MustCompile(`(?i)(^|[.\s_-])(dv|dovi)([.\s_-]|$)|dolby[\s.]*vision`)
var hlgTag = regexp.MustCompile(`(?i)(^|[.\s_-])hlg([.\s_-]|$)`)
var webTag = regexp.MustCompile(`(?i)(^|[.\s_-])web([.\s_-]|$)`)
var multiSeasonTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])S[0-9]{1,3}[.\s_-]*-[.\s_-]*(?:S)?[0-9]{1,3}(?:[.\s_-]|$)`)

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
	case strings.Contains(label, "Not listed by indexer"):
		return -1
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
		if json.Unmarshal(raw, &p) != nil {
			continue
		}
		// Expired completed or failed per-choice records are pruned from disk
		// on startup; interrupted-preparation markers (URL=="" && Error=="")
		// stay intact so a restart cannot repeat an interrupted grab.
		nameID := strings.TrimSuffix(entry.Name(), ".json")
		if releaseIDPattern.MatchString(nameID) && (p.URL != "" || p.Error != "") && time.Since(p.At) > 24*time.Hour {
			_ = os.Remove(filepath.Join(u.a.cfg.UsenetStateDir, entry.Name()))
			continue
		}
		if p.URL == "" || p.Error != "" {
			continue
		}
		prepared, ok := preparedPath(p.URL)
		if !ok || u.isBlocked(fileHealthKey(prepared)) {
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
		if p.Choice != nil && (p.Choice.SeasonPack || isSeasonPack(p.Choice.Release)) {
			continue
		}
		if title := releaseTitleFromURL(p.URL); title != "" && !isSeasonPack(title) {
			u.rememberPreparedLocked(title, p.URL)
		}
	}
}

// rememberChoice registers a release a list may show. A background search
// (pre-measuring) marks its new choices, so they are forgotten before any a
// viewer was shown. Return the lookup result so ranking does not walk
// the same season directory a second time for each indexer.
func (u *usenetService) rememberChoice(release usenetRelease, t target, displayTitle string, year int, background bool) streamEntry {
	return u.rememberChoiceWithHealth(context.Background(), release, t, displayTitle, year, background, nil)
}

func (u *usenetService) rememberChoiceWithHealth(ctx context.Context, release usenetRelease, t target, displayTitle string, year int, background bool, healthChecked map[string]bool) streamEntry {
	size, _ := strconv.ParseInt(release.value("size"), 10, 64)
	u.mu.Lock()
	previous, known := u.choices[release.ID]
	if !known {
		u.capChoicesLocked(background)
	}
	background = background && (!known || previous.background)
	info := choiceInfo{
		resolution: qualityFromFacts(release), background: background, seenAt: time.Now(),
		media: t.Kind + ":" + t.IMDb, indexer: release.Indexer, title: release.Title, displayTitle: displayTitle,
		evidence: release.subtitleLabel(), size: size, healthKey: releaseHealthKey(release), year: year, target: t,
		seasonPack:  release.value("release_scope") == "season_pack" || isSeasonPack(release.Title),
		danishAudio: hasDanishAudio(release), measured: isMeasured(release), measuredPath: measuredPath(release),
		needsDolbyVision: needsDolbyVision(release),
	}
	if info.measured {
		info.audio, info.subtitles = release.values("audio_languages"), release.values("subtitle_languages")
	}
	info.preferredPack = info.seasonPack && preferredPack(streamEntry{release: release, completeSeries: multiSeasonTag.MatchString(release.Title)})
	u.choices[release.ID] = info
	u.mu.Unlock()
	var raw string
	var ready bool
	if info.seasonPack {
		raw, ready = u.packedEpisode(info)
	} else {
		raw, ready = u.preparedFor(info.title)
	}
	if ready && !u.checkPreparedHealthy(ctx, raw, info, healthChecked) {
		raw, ready = "", false
	}
	// A measured copy is only bound to the prepared file it was measured
	// from: its card states that file's languages.
	if ready && releaseIDPattern.MatchString(release.ID) && u.validPrepared(raw) && (!info.measured || measuredUpload(info.measuredPath, raw, info.seasonPack)) {
		if err := u.persistReadyChoice(release.ID, raw, t, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
	return streamEntry{release: release, ready: ready, size: size, completeSeries: multiSeasonTag.MatchString(release.Title)}
}
func (u *usenetService) rememberPrepared(raw, title string) {
	urlTitle := releaseTitleFromURL(raw)
	if title == "" {
		title = urlTitle
	}
	if title == "" || isSeasonPack(title) || (urlTitle != "" && isSeasonPack(urlTitle)) {
		return
	}
	u.mu.Lock()
	u.rememberPreparedLocked(title, raw)
	u.mu.Unlock()
}

func (u *usenetService) rememberPreparedLocked(title, raw string) {
	key := normalizeReleaseTitle(title)
	if old, ok := u.preparedTitles[key]; ok && old != raw {
		u.forgetPreparedSizeLocked(old)
	}
	u.preparedTitles[key] = raw
}

func (u *usenetService) forgetPreparedSizeLocked(raw string) {
	if raw == "" {
		return
	}
	delete(u.preparedSizes, raw)
	if prepared, ok := preparedPath(raw); ok {
		delete(u.preparedSizes, prepared)
		delete(u.sizing, prepared)
	}
}

func (u *usenetService) evictPreparedLocked(title string) {
	key := normalizeReleaseTitle(title)
	if raw, ok := u.preparedTitles[key]; ok {
		u.forgetPreparedSizeLocked(raw)
	}
	delete(u.preparedTitles, key)
}

func (u *usenetService) evictPrepared(title string) {
	if title == "" {
		return
	}
	u.mu.Lock()
	u.evictPreparedLocked(title)
	u.mu.Unlock()
	u.forgetPremeasured(title, "")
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
		if entry.info.measured && !measuredUpload(entry.info.measuredPath, raw, entry.info.seasonPack) {
			continue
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
	u := &usenetService{a: a, healthBackend: a.cfg.ReleaseHealth, streams: map[string]*preparedStream{}, choices: map[string]choiceInfo{}, preparedTitles: map[string]string{}, preparedSizes: map[string]int64{}, sizing: map[string]uint64{}, blocked: map[string]time.Time{}, dead: map[string]time.Time{}, probed: map[string]time.Time{}, inflight: map[string]bool{}, client: &http.Client{Timeout: 130 * time.Second, Transport: mediaManagerTransport(a), CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
	if u.healthBackend != nil {
		u.healthWriter = newHealthPersistQueue(u.healthBackend, u.healthProfile())
	}
	u.loadPreparedTitles()
	u.loadHealth()
	u.loadWatchHistory()
	return u
}

// searchEntries asks Media Manager for t's releases (sharing the viewer-
// independent search & AltMount pass across device/Dolby Vision preferences)
// and returns every usable entry adapted and ordered for the current viewer.
func (u *usenetService) searchEntries(ctx context.Context, t target) ([]streamEntry, error) {
	entries, err := u.sharedRawSearchEntries(ctx, t)
	if err != nil {
		return nil, err
	}
	entries = applyDolbyVisionChoice(ctx, entries)
	if ranks := u.a.loadReliabilityRanks(ctx); len(ranks) > 0 {
		for index := range entries {
			entries[index].groupRank = reliabilityRankFor(ranks, entries[index].release.Title)
		}
	}
	// Kids prefer Danish speech before quality and before applying the limit.
	// Main keeps its resolution order, preferring Danish evidence within each
	// resolution tier.
	sort.SliceStable(entries, func(i, j int) bool {
		return entryLessKind(entries[i], entries[j], u.a.cfg.KidsMode, u.a.cfg.ReadyFirst, t.Kind == "series")
	})
	return entries, nil
}

func (u *usenetService) fetchRawSearchEntries(ctx context.Context, t target) ([]streamEntry, error) {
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
	if ctx.Value(backgroundSearch{}) != nil {
		in["background"] = true
	}
	if err := u.a.mm.do(ctx, "POST", "/api/v1/streaming/search", in, &result); err != nil {
		return nil, err
	}
	usable := make([]usenetRelease, 0, len(result.Releases))
	entries := make([]streamEntry, 0, len(result.Releases))
	healthChecked := map[string]bool{}
	for _, release := range result.Releases {
		key := releaseHealthKey(release)
		if u.isBlocked(key) || releaseBanned(release.Title) {
			continue
		}
		entries = append(entries, u.rememberChoiceWithHealth(ctx, release, t, title, year, ctx.Value(backgroundSearch{}) != nil, healthChecked))
		u.rememberPackMeasurement(u.choice(release.ID))
		usable = append(usable, release)
	}
	u.rememberSourceReport(t, title, result, usable)
	u.noteCompleteness(t, result.Providers)
	// The same file is often on several indexers: show it once, from the
	// copy with the best Danish subtitle evidence and the most metadata.
	groups := map[string][]streamEntry{}
	order := []string{}
	for _, entry := range entries {
		health := releaseHealthKey(entry.release)
		if u.isBlocked(health) {
			continue
		}
		entry.verified = u.recentlyProbed(health)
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
		best := u.pickGroupCopy(t, group, groupReady, groupVerified)
		best.ready, best.verified = groupReady, groupVerified
		best.completeSeries = multiSeasonTag.MatchString(best.release.Title)
		best.release.Sources = len(group)
		entries = append(entries, best)
	}
	return mergeSameFiles(entries), nil
}
