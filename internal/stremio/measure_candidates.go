package stremio

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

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
