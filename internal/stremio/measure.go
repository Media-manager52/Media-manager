package stremio

import (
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
	measurePerList     = 5
	measurePerDay      = 100
	measureParallel    = 2
	measureCooldown    = 30 * time.Minute
	measureListRefresh = 20 * time.Second
	// unknownSpeech is shown on kids cards whose spoken language is unknown.
	unknownSpeech = "Sprog ukendt"
)

var (
	measureBudget = &prewarmBudget{limit: measurePerDay}
	// measureSlots bounds the preparations measuring runs at once, across
	// profiles, so a viewer's own play is never queued behind them.
	measureSlots = make(chan struct{}, measureParallel)
)

type measureState struct {
	mu      sync.Mutex
	targets map[target]time.Time
}

var listMeasures measureState

// isMeasured reports whether Media Manager read this exact upload's file.
func isMeasured(r usenetRelease) bool {
	return len(r.values("media_measured")) > 0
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

// skipMeasuring lists indexers whose copies are never prepared just to be
// measured. treasure-maps scores accounts by grab patterns and replaces the
// API key of accounts it takes for streamers.
func skipMeasuring(indexer string) bool {
	return strings.Contains(strings.ToLower(indexer), "treasure")
}

// measureList picks up to measurePerList cards of a fresh stream list whose
// upload was not measured and measures them in the background.
func (u *usenetService) measureList(t target, streams []map[string]any) {
	ids := u.measureCandidates(t, streams)
	if len(ids) == 0 || !listMeasures.claim(t, time.Now()) {
		return
	}
	go u.measureChoices(t, ids)
}

func (u *usenetService) measureCandidates(t target, streams []map[string]any) []string {
	if !u.a.cfg.MeasureOnOpen || len(streams) == 0 || u.a.cfg.AltMountRoot == "" || u.a.cfg.MMBaseURL == "" {
		return nil
	}
	var ids []string
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) {
			continue
		}
		info := u.choice(id)
		// Season packs are left out: AltMount would register every episode
		// of the pack for one measurement.
		if info.target != t || info.measured || info.seasonPack || skipMeasuring(info.indexer) || multiSeasonTag.MatchString(info.title) || fightPart(info.title) > 1 || u.isPrepared(info.title) {
			continue
		}
		ids = append(ids, id)
		if len(ids) == measurePerList {
			break
		}
	}
	return ids
}

func (m *measureState) claim(t target, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.targets == nil || len(m.targets) >= maxPrewarmEntries {
		m.targets = map[target]time.Time{}
	}
	if at, ok := m.targets[t]; ok && now.Sub(at) < measureCooldown {
		return false
	}
	m.targets[t] = now
	return true
}

func (u *usenetService) measureChoices(t target, ids []string) {
	var wg sync.WaitGroup
	for _, id := range ids {
		if !measureBudget.take(time.Now()) {
			break
		}
		measureSlots <- struct{}{}
		wg.Add(1)
		go func(id string) {
			defer func() { <-measureSlots; wg.Done() }()
			if info := u.choice(id); u.isPrepared(info.title) {
				return
			}
			u.prewarm(id, "measuring")
			// Media Manager stores the measurement a moment after the
			// preparation; each finished card refreshes the list on its own,
			// so a quick first card is not held back by a slow last one.
			time.AfterFunc(measureListRefresh, func() { u.a.dropStreams(t) })
		}(id)
	}
	wg.Wait()
}

// dropStreams forgets one title's cached stream list, so the next request
// builds it again with what was measured.
func (a *addon) dropStreams(t target) {
	a.streamsMu.Lock()
	delete(a.streamsCache, t.Kind+":"+t.stremioID())
	a.streamsMu.Unlock()
}
