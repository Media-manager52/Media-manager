package stremio

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Measuring when a stream list opens: the top cards whose file has not been
// read yet are prepared in the background. Preparing registers the upload with
// AltMount (one NZB from the indexer, nothing is downloaded); Media Manager
// then reads the file's tracks and the upload's NFO and remembers them for
// that exact upload. The next time the list opens, those cards say which
// languages are really spoken and subtitled, and they start at once.
const (
	measurePerList  = 5
	measurePerDay   = 100
	measureParallel = 2
	measureCooldown = 30 * time.Minute
	// unknownSpeech is shown on kids cards whose spoken language is unknown.
	unknownSpeech = "Ukendt sprog"
	// maybeDanishSpeech is the speech of an unmeasured NORDiC.ENG upload.
	maybeDanishSpeech = "Engelsk og måske dansk tale"
)

// nordicEnglishTag is the scene convention for an upload with Nordic voice
// tracks besides the English one (Klaus.2019.NORDiC.ENG..., Minions and
// Monsters NORDiC.ENG: English plus Danish, Finnish, Norwegian, Swedish
// audio). NORDiC on its own mostly marks Nordic subtitles over English audio,
// so only the pair counts, and only as a hint until the file is measured.
var nordicEnglishTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:nordic[.\s_-]eng(?:lish)?|eng(?:lish)?[.\s_-]nordic)(?:[.\s_-]|$)`)

// mayHaveDanishSpeech reports an unmeasured upload whose name suggests a Danish
// voice track.
func mayHaveDanishSpeech(r usenetRelease) bool {
	return !isMeasured(r) && !hasDanishAudio(r) && nordicEnglishTag.MatchString(r.Title)
}

// measureRefreshes are when a title's cached list is dropped after one of
// its cards was prepared: Media Manager stores the measurement a moment
// after the preparation, usually within seconds, at most about a minute
// and a half for a cold file.
var measureRefreshes = []time.Duration{15 * time.Second, 95 * time.Second}

var (
	// measureSlots bounds the preparations measuring runs at once, across
	// profiles, so a viewer's own play is never queued behind them.
	measureSlots = make(chan struct{}, measureParallel)
)

// measureState is one profile's cooldown per title and daily budget: the
// kids profile keeps its own measurements however much the adults browse.
type measureState struct {
	mu      sync.Mutex
	targets map[target]time.Time
	budget  prewarmBudget
}

func (m *measureState) takeBudget(now time.Time) bool {
	m.budget.mu.Lock()
	if m.budget.limit == 0 {
		m.budget.limit = measurePerDay
	}
	m.budget.mu.Unlock()
	return m.budget.take(now)
}

// Facts Media Manager adds to a release whose exact upload was measured.
const (
	measuredFactName   = "media_measured"
	measuredPathName   = "measured_path"
	measuredFieldsName = "media_measured_fields"
)

// measuredLanguageFacts are the facts a measurement states about one exact
// file; they must not describe a card that plays another file.
var measuredLanguageFacts = map[string]bool{measuredFactName: true, measuredPathName: true, "audio_languages": true,
	"subtitle_languages": true, "forced_subtitle_languages": true, "extra_audio_languages": true}

// isMeasured reports whether Media Manager read this exact upload's file.
func isMeasured(r usenetRelease) bool {
	return len(r.values(measuredFactName)) > 0
}

func measuredPath(r usenetRelease) string {
	return r.value(measuredPathName)
}

// measuredUpload reports whether a prepared file belongs to the measured
// upload: the measured file itself, or for a season pack another episode in
// the same prepared upload. AltMount keeps every prepared NZB in its own
// folder, and a season pack has the same spoken and subtitle languages in
// every episode (upload rules), so one measured episode describes the pack's
// other episodes. A film is only ever its measured file.
func measuredUpload(measured, raw string, pack bool) bool {
	a, okA := preparedPath(measured)
	b, okB := preparedPath(raw)
	if !okA || !okB {
		return measured == raw
	}
	if a == b || !pack {
		return a == b
	}
	rootA, okA := packRootOf(a)
	rootB, okB := packRootOf(b)
	return okA && okB && rootA == rootB
}

// withoutMeasurement drops what a measurement said about its file: the
// language facts and every detail Media Manager filled in from the file
// (listed in media_measured_fields).
func withoutMeasurement(r usenetRelease) usenetRelease {
	drop := map[string]bool{measuredFieldsName: true}
	for name := range measuredLanguageFacts {
		drop[name] = true
	}
	for _, name := range r.values(measuredFieldsName) {
		drop[name] = true
	}
	facts := make([]releaseFact, 0, len(r.Facts))
	for _, fact := range r.Facts {
		if !drop[fact.Name] {
			facts = append(facts, fact)
		}
	}
	r.Facts = facts
	return r
}

// dolbyVisionOnlyLabel is shown on a card whose measured file is Dolby
// Vision without an HDR10 fallback (profile 5): players and TVs without
// Dolby Vision show it in purple and green.
const dolbyVisionOnlyLabel = "Kræver Dolby Vision-tv"

// needsDolbyVision reports a measured Dolby Vision track with no HDR10 base
// layer (profile 5, compatibility id 0).
func needsDolbyVision(r usenetRelease) bool {
	return isMeasured(r) && (r.value("dv_profile") == "5" || r.value("dv_compatibility") == "0")
}

// hasDanish reports whether a language list names Danish, by code or name
// ("da", "dan", "Danish", "Dansk").
func hasDanish(values []string) bool {
	for _, value := range values {
		for _, code := range strings.FieldsFunc(value, func(c rune) bool { return c == ',' || c == '/' || c == ';' || c == '|' }) {
			if isDanishCode(code) {
				return true
			}
		}
	}
	return false
}

// pickGroupCopy chooses which copy of one release name a card shows and
// plays. A card plays the prepared file when the name is ready, whichever
// indexer's copy it came from, so a copy's measured facts only count when
// they were read from that very file. Otherwise a measured copy leads: the
// card then plays and describes the same upload.
func (u *usenetService) pickGroupCopy(t target, group []streamEntry, groupReady, groupVerified bool) streamEntry {
	readyPath := ""
	for _, entry := range group {
		if entry.ready {
			readyPath = u.readyPathFor(t, entry.release)
			break
		}
	}
	candidates := make([]streamEntry, 0, len(group))
	for _, entry := range group {
		if isMeasured(entry.release) && groupReady && (readyPath == "" || !measuredUpload(measuredPath(entry.release), readyPath, isSeasonPackEntry(entry))) {
			entry.release = withoutMeasurement(entry.release)
			u.forgetMeasurement(t, entry.release, readyPath)
		}
		if groupReady || !groupVerified || entry.verified || isMeasured(entry.release) {
			candidates = append(candidates, entry)
		}
	}
	best := candidates[0]
	bestRank := subtitleEvidenceRank(best.release.subtitleLabel())
	bestMeta := metadataScore(best.release)
	for _, entry := range candidates[1:] {
		rank := subtitleEvidenceRank(entry.release.subtitleLabel())
		meta := metadataScore(entry.release)
		measured, bestMeasured := isMeasured(entry.release), isMeasured(best.release)
		better := measured && !bestMeasured || measured == bestMeasured && (rank > bestRank ||
			rank == bestRank && meta > bestMeta ||
			rank == bestRank && meta == bestMeta && entry.size > 0 && (best.size == 0 || entry.size < best.size))
		if better {
			best, bestRank, bestMeta = entry, rank, meta
		}
	}
	if !isMeasured(best.release) {
		// Gaps are filled from the other copies of the name, never from a
		// measured copy (its facts describe another upload's file).
		others := make([]streamEntry, 0, len(group))
		for _, entry := range group {
			if !isMeasured(entry.release) {
				others = append(others, entry)
			}
		}
		best.release = mergeQualityFacts(best.release, others)
	}
	return best
}

// forgetMeasurement makes a choice whose measurement was dropped behave like
// any other copy of a ready name: it plays the ready file.
func (u *usenetService) forgetMeasurement(t target, release usenetRelease, readyPath string) {
	u.mu.Lock()
	info, ok := u.choices[release.ID]
	if ok {
		info.measured, info.measuredPath = false, ""
		info.resolution = qualityFromFacts(release)
		info.needsDolbyVision, info.audio, info.subtitles = false, nil, nil
		info.evidence, info.danishAudio = release.subtitleLabel(), hasDanishAudio(release)
		u.choices[release.ID] = info
	}
	u.mu.Unlock()
	if ok && readyPath != "" && !info.seasonPack && releaseIDPattern.MatchString(release.ID) && u.validPrepared(readyPath) {
		if err := u.persistReadyChoice(release.ID, readyPath, t, info); err != nil {
			logf("Could not persist reused stream selection")
		}
	}
}

// readyPathFor is the file a ready card of this release name plays.
func (u *usenetService) readyPathFor(t target, release usenetRelease) string {
	if release.value("release_scope") == "season_pack" || isSeasonPack(release.Title) {
		raw, _ := u.packedEpisode(choiceInfo{title: release.Title, target: t, seasonPack: true})
		return raw
	}
	raw, _ := u.preparedFor(release.Title)
	return raw
}

// skipMeasuring lists indexers whose copies are never prepared just to be
// measured. treasure-maps scores accounts by grab patterns and replaces the
// API key of accounts it takes for streamers.
func skipMeasuring(indexer string) bool {
	return strings.Contains(strings.ToLower(indexer), "treasure")
}

// measureList picks up to measurePerList cards of a fresh stream list whose
// upload was not measured and measures them in the background. claimed is
// the card the list prewarm is already preparing.
func (u *usenetService) measureList(t target, streams []map[string]any, claimed string) {
	ids := u.measureCandidates(t, streams, claimed)
	if len(ids) == 0 || !u.measures.claim(t, time.Now()) {
		return
	}
	go u.measureChoices(t, ids)
}

func (u *usenetService) measureCandidates(t target, streams []map[string]any, claimed string) []string {
	if !u.a.cfg.MeasureOnOpen || len(streams) == 0 || u.a.cfg.AltMountRoot == "" || u.a.cfg.MMBaseURL == "" {
		return nil
	}
	var ids []string
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) || id == claimed {
			continue
		}
		info := u.choice(id)
		// A season pack is measured from one episode (its languages are
		// every episode's); a whole-series pack is left out.
		if info.target != t || info.measured || skipMeasuring(info.indexer) || multiSeasonTag.MatchString(info.title) || fightPart(info.title) > 1 || u.choiceReady(info) {
			continue
		}
		ids = append(ids, id)
	}
	// Cards whose name suggests Danish speech are measured first: they are
	// the ones a child is most likely to want; among them a season pack
	// first, which covers the season.
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := u.choice(ids[i]), u.choice(ids[j])
		na, nb := nordicEnglishTag.MatchString(a.title), nordicEnglishTag.MatchString(b.title)
		if na != nb {
			return na
		}
		return a.preferredPack && !b.preferredPack
	})
	if len(ids) > measurePerList {
		ids = ids[:measurePerList]
	}
	return ids
}

func (m *measureState) claim(t target, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if at, ok := m.targets[t]; ok && now.Sub(at) < measureCooldown {
		return false
	}
	if m.targets == nil || len(m.targets) >= maxPrewarmEntries {
		m.targets = map[target]time.Time{}
	}
	m.targets[t] = now
	return true
}

func (u *usenetService) measureChoices(t target, ids []string) {
	var wg sync.WaitGroup
	batchCap := len(ids)
	if u.a != nil && u.a.playbackShieldActive() && batchCap > 1 {
		// Under active playback, throttle speculative per-list measurements to
		// one candidate so ffprobe bursts do not contend with live AltMount I/O.
		batchCap = 1
	}
	ids = ids[:batchCap]
	for _, id := range ids {
		measureSlots <- struct{}{}
		// The list prewarm or a viewer may have prepared it meanwhile.
		if info := u.choice(id); u.choiceReady(info) || !u.measures.takeBudget(time.Now()) {
			<-measureSlots
			continue
		}
		wg.Add(1)
		go func(id string) {
			defer func() { <-measureSlots; wg.Done() }()
			if u.measureOne(id) {
				u.refreshAfterMeasuring(t)
			}
		}(id)
	}
	wg.Wait()
}

// measureOne prepares exactly this choice. Unlike a prewarm it never falls
// back to another release: measuring must not grab a copy it was told to
// leave alone (treasure-maps, a season pack) or bypass its daily budget.
func (u *usenetService) measureOne(id string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), prewarmTimeout)
	defer cancel()
	info := u.choice(id)
	raw, err := u.prepare(ctx, id)
	if err != nil {
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		logf("could not prepare %s for measuring: %v", info.title, err)
		return false
	}
	u.rememberReady(info, raw)
	u.markReleaseHealthy(info.healthKey)
	logf("prepared %s for measuring", info.title)
	return true
}

// choiceReady reports a choice whose file is prepared: a saved season pack
// holding its episode, or a prepared release.
func (u *usenetService) choiceReady(info choiceInfo) bool {
	if info.seasonPack {
		_, ok := u.packedEpisode(info)
		return ok
	}
	return u.isPrepared(info.title)
}

// rememberReady remembers a prepared choice: a season pack as a saved pack,
// anything else as a prepared release.
func (u *usenetService) rememberReady(info choiceInfo, raw string) {
	if info.seasonPack {
		u.rememberPack(info, raw)
		return
	}
	u.rememberPrepared(raw, info.title)
}

// refreshAfterMeasuring drops t's cached list once Media Manager has had
// time to store the measurement of a card just prepared.
func (u *usenetService) refreshAfterMeasuring(t target) {
	if u.a.cfg.MMBaseURL == "" {
		return
	}
	for _, after := range measureRefreshes {
		time.AfterFunc(after, func() { u.a.dropStreams(t) })
	}
}

// dropStreams forgets one title's cached stream list, so the next request
// builds it again with what was measured.
func (a *addon) dropStreams(t target) {
	key := t.Kind + ":" + t.stremioID()
	if a.usenet != nil {
		a.usenet.dropRawSearch(key)
	}
	a.streamsMu.Lock()
	matches := func(k string) bool { return k == key || strings.HasPrefix(k, key+"|") }
	for k := range a.streamsCache {
		if matches(k) {
			delete(a.streamsCache, k)
		}
	}
	for k, load := range a.streamLoads {
		if matches(k) {
			load.stale = true
		}
	}
	a.streamsMu.Unlock()
}
