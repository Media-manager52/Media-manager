package stremio

import (
	"context"
	"sort"
	"strings"
	"time"
)

// skipMeasuring lists indexers whose copies are never prepared just to be
// measured. treasure-maps scores accounts by grab patterns and replaces the
// API key of accounts it takes for streamers.
func skipMeasuring(indexer string) bool {
	return strings.Contains(strings.ToLower(indexer), "treasure")
}

// A list owns at most one speculative preparation, even across device
// variants. Checking mount state and refreshing reserves stay off the request.
func (u *usenetService) measureList(t target, streams []map[string]any, claimed string) {
	if len(streams) == 0 || !u.a.measureOnOpen() || !u.measures.claim(t, time.Now()) {
		return
	}
	go func() {
		if !u.measures.start(t) {
			return
		}
		defer u.measures.finish(t)
		if u.listCovered(t, streams) {
			return
		}
		ids := u.measureCandidates(t, streams, claimed)
		if len(ids) > 0 {
			u.measureChoices(t, ids)
		}
	}()
}

func (u *usenetService) listCovered(t target, streams []map[string]any) bool {
	libraryListed := false
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		if strings.Contains(address, "/play/") || strings.Contains(address, "/share/") {
			libraryListed = true
		}
		if u.a.cfg.KidsMode {
			continue
		}
		if _, id, ok := strings.Cut(address, "/usenet/"); ok && releaseIDPattern.MatchString(id) {
			info := u.choice(id)
			if info.target == t && !info.unreadable && !info.needsDolbyVision && info.lastResort == lastResortNone && !cinemaCopy(info.title) && !u.isBlocked(info.healthKey) && !releaseBannedFor(t, info.title) && !releaseFailedFor(t, info.title) && u.choiceReady(info) {
				return true
			}
		}
	}
	if !u.a.cfg.KidsMode {
		return libraryListed
	}
	u.a.streamsMu.Lock()
	library := u.a.libraryDanish[t.Kind+":"+t.stremioID()]
	u.a.streamsMu.Unlock()
	return libraryListed && library || u.listHasReadyDanish(streams)
}

func (u *usenetService) canRestore(info choiceInfo) bool {
	if u.a.cfg.KidsMode {
		return info.danishAudio
	}
	return info.measuredPath != ""
}

func (u *usenetService) measureCandidates(t target, streams []map[string]any, claimed string) []string {
	if !u.a.measureOnOpen() || len(streams) == 0 || u.a.cfg.AltMountRoot == "" || u.a.cfg.MMBaseURL == "" {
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
		if info.target != t || info.unreadable || info.needsDolbyVision || info.lastResort != lastResortNone || info.measured && !u.canRestore(info) ||
			cinemaCopy(info.title) || releaseBannedFor(t, info.title) || releaseFailedFor(t, info.title) || skipMeasuring(info.indexer) || coversSeveralSeasons(info.title) || fightPart(info.title) > 1 || u.choiceReady(info) {
			continue
		}
		ids = append(ids, id)
	}
	// Cards whose name suggests Danish speech are measured first: they are
	// the ones a child is most likely to want; among them a season pack
	// first, which covers the season.
	sort.SliceStable(ids, func(i, j int) bool {
		a, b := u.choice(ids[i]), u.choice(ids[j])
		if a.measured != b.measured {
			return a.measured
		}
		if a.cached != b.cached && !u.a.cfg.KidsMode {
			return a.cached
		}
		if pa, pb := a.forecast.priority(u.a.cfg.KidsMode), b.forecast.priority(u.a.cfg.KidsMode); pa != pb {
			return pa > pb
		}
		if a.cached != b.cached {
			return a.cached
		}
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
	// Drop speculative work under pressure instead of building a queue
	// of stale requests. An explicit play always has its own path.
	select {
	case measureSlots <- struct{}{}:
	default:
		return
	}
	defer func() { <-measureSlots }()
	ctx, cancel := context.WithTimeout(context.Background(), prewarmTimeout)
	defer cancel()
	u.refreshReserve(ctx)
	for _, id := range ids {
		info := u.listedChoice(id)
		if info.target != t || !u.a.measureOnOpen() || u.isBlocked(info.healthKey) || releaseBannedFor(t, info.title) || releaseFailedFor(t, info.title) ||
			u.choiceReady(info) || u.indexerOff(info.indexer) || info.unreadable || info.needsDolbyVision || info.measured && !u.canRestore(info) {
			continue
		}
		settleGrab := u.reserveGrab(info)
		if settleGrab == nil {
			continue
		}
		if !u.measures.takeBudget(time.Now()) {
			settleGrab(nil)
			return
		}
		work, cost := meteredPreparation(ctx, info.cached)
		err := u.measureOne(work, id)
		settleGrab(cost)
		if err == nil {
			u.refreshAfterMeasuring(t)
		}
		u.recordOpenMeasurement(info, cost, err)
		return
	}
}

// Measure only the selected upload. An automatic fallback would bypass
// the eligibility checks and could incur a second, unbudgeted grab.
func (u *usenetService) measureOne(ctx context.Context, id string) error {
	info := u.choice(id)
	raw, err := u.prepare(ctx, id)
	if err != nil {
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		return err
	}
	u.rememberReady(info, raw)
	u.markReleaseHealthy(info.healthKey)
	return nil
}

// choiceReady reports a choice whose file is prepared: a saved season pack
// holding its episode, or a prepared release.
func (u *usenetService) choiceReady(info choiceInfo) bool {
	if info.seasonPack {
		raw, ok := u.packedEpisode(info)
		return ok && u.validPrepared(raw)
	}
	raw, ok := u.preparedFor(info.title)
	return ok && u.validPrepared(raw)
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
