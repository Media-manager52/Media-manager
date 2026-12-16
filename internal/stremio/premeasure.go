package stremio

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Pre-measuring (kids profile only). Measuring when a list opens (measure.go)
// comes too late for the list a child sees first: preparing and reading a file
// takes seconds to a minute, and Nuvio does not fetch an open list again. So
// the kids profile goes through its films ahead of time and makes sure each
// has one upload that is prepared in AltMount and whose Danish speech was
// measured from the file itself (premeasure_pass.go orders the films: the
// first screen of the home rows first, then the rest of the rows and, with
// STREMIO_KIDS_PREMEASURE_SCOPE=catalog, every other film of the catalog):
//
//   - A film whose library file has a measured Danish track is covered.
//   - A list that already has a ready, measured Danish card (not Dolby Vision
//     without an HDR10 fallback) is covered.
//   - A measured Danish upload that is no longer ready is prepared again.
//   - Otherwise the most promising unmeasured upload is prepared, which makes
//     Media Manager measure it exactly as for a viewer. Promising: a Danish
//     original, a Danish voice track named by the name or the indexer, or a
//     NORDiC.ENG upload; after those, a Danish name tag (DANiSH, DAN.ENG).
//     1080p comes before 720p and 2160p, and a Dolby Vision name last. If its
//     file has no Danish speech, the next promising upload is tried, until
//     the film is covered or no promising upload is left.
//
// Searches, grabs and preparations go through Media Manager exactly as for a
// viewer, so every indexer's own limits, pauses and Media Manager's grab
// allowances apply. treasure-maps copies and season packs are never prepared
// (skipMeasuring). Each run writes a report with every film's outcome, the
// reason a film is still missing, and the preparations per indexer.
//
// A covered film is remembered with its prepared file: after a restart its
// card is still "ready" as long as the file is on the AltMount mount, not only
// for the 24 hours a viewer's preparation is kept.
const (
	premeasureDefaultDepth = 8
	premeasureDir          = "premeasure"
	firstListsMaxBytes     = 2 << 20
	// premeasureForget drops a covered film whose file has been gone from
	// the mount this long.
	premeasureForget = 90 * 24 * time.Hour
	// A film checked outside the first screen is checked again after
	// premeasureRecheck, or after premeasureRecheckLimited when an indexer
	// had reached its limit or did not answer (its uploads were missing).
	premeasureRecheck        = 7 * 24 * time.Hour
	premeasureRecheckLimited = 20 * time.Hour
	// premeasureFirstScreenRecheck: a covered first-screen film checked
	// this recently is not searched again when the addon restarts.
	premeasureFirstScreenRecheck = 12 * time.Hour
)

var (
	// premeasureMeasureWait bounds the wait for Media Manager's measurement
	// of a prepared upload (it gives up reading after 90 seconds).
	premeasureMeasureWait atomic.Int64
	premeasurePoll        atomic.Int64
	// premeasureIncompleteWait is how long a search that left a slow
	// provider (OldBoys) loading is given before it is asked again; Media
	// Manager keeps such a list for 30 seconds.
	premeasureIncompleteWait = 35 * time.Second
	// premeasureVisibleWait is how long a just-prepared file may take to
	// appear on the AltMount mount.
	premeasureVisibleWait = 10 * time.Second
	// premeasureSearchGap spaces consecutive background pre-measure searches
	// across profiles just past the 3 s Newznab pacing floor AFTER an uncached
	// search finishes, so parallel night workers (including 4 s two-step series
	// searches) do not collide into the 2.5 s browse soft deadline and stall
	// for premeasureIncompleteWait. Live viewer searches never use this gate.
	premeasureSearchGap    = 3200 * time.Millisecond
	premeasureCacheSkip    = 50 * time.Millisecond
	premeasureSearchSlot   = make(chan struct{}, 1)
	premeasureSearchGateMu sync.Mutex
	premeasureNextSearchAt time.Time
)

func init() {
	premeasureMeasureWait.Store(int64(100 * time.Second))
	premeasurePoll.Store(int64(4 * time.Second))
}

func premeasureMeasureWaitDuration() time.Duration {
	return time.Duration(premeasureMeasureWait.Load())
}
func premeasurePollDuration() time.Duration { return time.Duration(premeasurePoll.Load()) }

func setPremeasureSearchGap(gap time.Duration) func() {
	premeasureSearchGateMu.Lock()
	prevGap := premeasureSearchGap
	premeasureSearchGap = gap
	premeasureNextSearchAt = time.Time{}
	premeasureSearchGateMu.Unlock()
	return func() {
		premeasureSearchGateMu.Lock()
		premeasureSearchGap = prevGap
		premeasureNextSearchAt = time.Time{}
		premeasureSearchGateMu.Unlock()
	}
}

func runPacedPremeasureSearch(ctx context.Context, fn func() ([]streamEntry, bool, error)) ([]streamEntry, error) {
	premeasureSearchGateMu.Lock()
	gap := premeasureSearchGap
	premeasureSearchGateMu.Unlock()
	if gap <= 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries, _, err := fn()
		return entries, err
	}
	select {
	case premeasureSearchSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-premeasureSearchSlot }()

	premeasureSearchGateMu.Lock()
	gap = premeasureSearchGap
	wait := time.Until(premeasureNextSearchAt)
	premeasureSearchGateMu.Unlock()
	if gap > 0 && wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	started := time.Now()
	entries, incomplete, err := fn()
	if gap > 0 && time.Since(started) >= premeasureCacheSkip {
		// When providers miss the browse deadline they keep running in the
		// background; give them an extra pacing window before the next worker
		// starts so late completions do not collide with the next search.
		cooldown := gap
		if incomplete {
			cooldown *= 2
		}
		premeasureSearchGateMu.Lock()
		premeasureNextSearchAt = time.Now().Add(cooldown)
		premeasureSearchGateMu.Unlock()
	}
	return entries, err
}

// Outcomes of one film in a night's report.
const (
	premeasureLibrary = "library" // a library file has Danish speech
	premeasureReady   = "ready"   // a ready, measured Danish upload was there already
	premeasureCovered = "covered" // covered tonight
	premeasureMissing = "missing" // still no ready Danish upload; see the reason
)

// Results of one tried upload.
const (
	attemptDanish        = "Dansk tale"
	attemptDanishDV      = "Dansk tale, men kræver Dolby Vision-tv"
	attemptNoDanish      = "Ingen dansk tale"
	attemptNotMeasured   = "Klargjort, men ikke målt"
	attemptPreparedAgain = "Målt dansk udgave klargjort igen"
	attemptNotReady      = "Målt dansk udgave klargjort igen, men den blev ikke klar"
	attemptFailedPrefix  = "Klargøring fejlede: "
)

var (
	premeasureClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	// danishNameTag is a Danish tag in an upload's name that does not by
	// itself say the voice is Danish (DANiSH also marks Danish subtitles).
	danishNameTag = regexp.MustCompile(`(?i)(?:^|[.\s_-])(?:danish|dansk|dkdub|dan[.\s_-]eng|eng[.\s_-]dan)(?:[.\s_-]|$)`)
)

// loadPremeasureSettings reads STREMIO_KIDS_PREMEASURE_AT, _SCOPE, _ROWS and
// _DEPTH.
func loadPremeasureSettings(cfg *config) error {
	return loadPremeasureSettingsFor(cfg, "KIDS_PREMEASURE_")
}

// loadPremeasureSettingsFor reads STREMIO_<prefix>AT, _SCOPE, _ROWS and _DEPTH.
func loadPremeasureSettingsFor(cfg *config, prefix string) error {
	at := strings.TrimSpace(getenv(prefix + "AT"))
	if at != "" && !premeasureClock.MatchString(at) {
		return fmt.Errorf("STREMIO_%sAT must be a time of day such as 05:30", prefix)
	}
	cfg.PremeasureAt = at
	switch scope := strings.TrimSpace(getenv(prefix + "SCOPE")); scope {
	case "", "home":
		cfg.PremeasureCatalog = false
	case "catalog":
		cfg.PremeasureCatalog = true
	default:
		return fmt.Errorf("STREMIO_%sSCOPE must be home or catalog", prefix)
	}
	cfg.PremeasureRows = nil
	for _, row := range strings.Split(getenv(prefix+"ROWS"), ",") {
		if row = strings.TrimSpace(row); row != "" {
			cfg.PremeasureRows = append(cfg.PremeasureRows, row)
		}
	}
	cfg.PremeasureDepth = premeasureDefaultDepth
	if raw := strings.TrimSpace(getenv(prefix + "DEPTH")); raw != "" {
		depth, err := strconv.Atoi(raw)
		if err != nil || depth < 1 || depth > catalogPageSize {
			return fmt.Errorf("STREMIO_%sDEPTH must be a number from 1 to %d", prefix, catalogPageSize)
		}
		cfg.PremeasureDepth = depth
	}
	return nil
}

// premeasureOne covers one film, or says why it could not. Outside the first
// screen a film covered or checked recently is not searched again.
func (a *addon) premeasureOne(ctx context.Context, film premeasureFilm) premeasureResult {
	return a.premeasureOneWith(ctx, film, false)
}

// premeasureOneWith is premeasureOne; force ignores a recent checked outcome so
// the owner's single-title retry really measures the title again.
func (a *addon) premeasureOneWith(ctx context.Context, film premeasureFilm, force bool) (result premeasureResult) {
	u := a.usenet
	t := film.target()
	ctx = context.WithValue(ctx, backgroundSearch{}, true)
	u.refreshReserve(ctx)
	result = premeasureResultFor(film)
	if !force {
		if earlier, ok := u.premeasureShortcut(film, time.Now()); ok {
			return earlier
		}
	}
	defer func() {
		if ctx.Err() != nil {
			return
		}
		// A slow or refused preparation or measurement says nothing about
		// the film: it is checked again tomorrow, not in a week.
		for _, attempt := range result.Attempts {
			if attempt.Result == attemptNotMeasured || attempt.Result == attemptNotReady || strings.HasPrefix(attempt.Result, attemptFailedPrefix) {
				result.Limited = true
			}
		}
		u.rememberChecked(result)
	}()
	// The next list for the film is built from what tonight found.
	defer a.dropStreams(t)
	if a.libraryHasDanishSpeech(ctx, t) {
		result.Outcome, result.Reason = premeasureLibrary, "Biblioteksfil med dansk tale"
		return result
	}
	danishOriginal := strings.EqualFold(film.Language, "da")
	tried := map[string]bool{}
	rejected := 0
	explored, explorePaused := false, false
	for {
		if ctx.Err() != nil {
			result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
			return result
		}
		entries, err := u.premeasureSearch(ctx, t)
		if err != nil {
			result.Outcome, result.Reason, result.Limited = premeasureMissing, "Søgningen hos indexerne fejlede", true
			return result
		}
		key := t.Kind + ":" + t.stremioID()
		result.Limited = u.wasLimited(key) || u.wasIncomplete(key)
		if entry, ok := u.readyDanishEntry(t, entries); ok {
			result.Outcome, result.Reason = premeasureReady, "Der var allerede en klar udgave med målt dansk tale"
			if len(result.Attempts) > 0 {
				result.Outcome, result.Reason = premeasureCovered, "Udgave med dansk tale målt og klargjort i nat"
			}
			result.Release = entry.release.Title
			u.rememberPremeasured(t, entry.release.Title)
			return result
		}
		next, ok := u.pickPremeasureCandidate(t, entries, tried, danishOriginal)
		if !ok && !explored && len(result.Attempts) == 0 {
			// No upload hints at Danish speech: measure one of the uploads
			// that most often have it anyway, within tonight's budget.
			// Exploring is the most speculative background measurement, so it
			// waits for the Playback Shield before spending any budget.
			if a.lanePaused(ctx, LaneExplore) {
				explorePaused = true
				logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
			} else {
				if !a.waitForPlaybackShield(ctx, time.Time{}) {
					result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
					return result
				}
				if a.lanePaused(ctx, LaneExplore) {
					explorePaused = true
					logf("premeasure: udforskning er sat på pause; måler ikke %s", film.Name)
				} else if candidate, found := u.pickExploreCandidate(t, entries, tried); found && u.takeExplore() {
					next, ok, explored = candidate, true, true
				}
			}
		}
		if !ok && u.pickCandidate(t, entries, tried, danishOriginal, false) {
			// The promising uploads are on indexers whose grabs are kept
			// for viewers today.
			result.Outcome, result.Limited = premeasureMissing, true
			result.Reason = "De lovende udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
			return result
		}
		if !ok {
			result.Outcome = premeasureMissing
			if explorePaused {
				result.Reason = "Udforskning er sat på pause"
			} else {
				result.Reason = premeasureMissingReason(entries, result.Attempts, u.readyUnmeasured(t, entries, danishOriginal))
			}
			if result.Limited {
				result.Reason += " (en indexer svarede ikke, var langsom eller havde nået sin grænse, eller en klargøring fejlede; prøves igen i morgen)"
			}
			return result
		}
		info := u.choice(next.id)
		attempt := premeasureAttempt{Release: next.entry.release.Title, Indexer: info.indexer, Explored: explored}
		if !u.takeGrab(info.indexer) {
			// Down to the viewers' reserve since it was chosen: the next
			// choice takes another indexer's copy, or the film comes back
			// tomorrow. The name is not marked tried.
			result.Limited = true
			if rejected++; rejected < 3 {
				continue
			}
			result.Outcome = premeasureMissing
			result.Reason = "De lovende udgaver ligger kun hos indexere, hvis resterende grabs i dag er gemt til seerne; prøves igen i morgen"
			return result
		}
		tried[normalizeReleaseTitle(next.entry.release.Title)] = true
		var raw string
		if next.remeasure {
			// Ready but never measured (Media Manager's measuring was busy):
			// asking Media Manager to prepare it again measures it; the
			// file and the NZB are usually reused.
			if !a.waitForPlaybackShield(ctx, time.Time{}) {
				result.Outcome, result.Reason = premeasureMissing, "Natjobbet blev afbrudt"
				return result
			}
			if raw, err = u.prepareUpstream(ctx, next.id); err == nil {
				u.rememberReady(info, raw)
			}
		} else {
			raw, err = u.premeasurePrepare(ctx, next.id)
		}
		if err != nil {
			attempt.Result = attemptFailedPrefix + err.Error()
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		u.waitOnMount(ctx, raw)
		if next.again {
			// A new copy of the NZB is measured again before its card
			// says Danish speech for the new file.
			attempt.Result = attemptPreparedAgain
			if !u.waitReadyDanish(ctx, t) {
				attempt.Result = attemptNotReady
			}
			result.Attempts = append(result.Attempts, attempt)
			continue
		}
		measured, ok := u.waitMeasured(ctx, t, next.entry.release.Title)
		switch {
		case !ok:
			attempt.Result = attemptNotMeasured
		case hasDanishAudio(measured) && needsDolbyVision(measured):
			attempt.Result = attemptDanishDV
		case hasDanishAudio(measured):
			attempt.Result = attemptDanish
		default:
			attempt.Result = attemptNoDanish
		}
		if ok {
			attempt.Audio = measured.values("audio_languages")
		}
		result.Attempts = append(result.Attempts, attempt)
	}
}

// libraryHasDanishSpeech reports a current library file of t whose measured
// tracks include Danish speech.
func (a *addon) libraryHasDanishSpeech(ctx context.Context, t target) bool {
	status, err := a.status(ctx, t)
	return err == nil && filesHaveDanishSpeech(status.Files)
}

func filesHaveDanishSpeech(files []managedFile) bool {
	for _, file := range files {
		if file.QualityEvidence != nil && hasDanish(file.QualityEvidence.Facts.AudioLanguages) {
			return true
		}
	}
	return false
}

func (a *addon) recordLibraryDanish(t target, danish bool) {
	if !a.cfg.KidsMode {
		return
	}
	a.streamsMu.Lock()
	if a.libraryDanish == nil {
		a.libraryDanish = make(map[string]bool)
	}
	if len(a.libraryDanish) >= streamCacheLimit {
		clear(a.libraryDanish)
	}
	a.libraryDanish[t.Kind+":"+t.stremioID()] = danish
	a.streamsMu.Unlock()
}

// noteKidsList records a kids movie list a viewer was shown: how often a
// child's first list has a ready Danish upload. A list that failed or whose
// viewer left before it came is not a list the viewer saw.
func (a *addon) noteKidsList(ctx context.Context, t target, streams []map[string]any, err error) {
	if err != nil || ctx.Err() != nil || !a.cfg.KidsMode || a.usenet == nil {
		return
	}
	a.streamsMu.Lock()
	danish := a.libraryDanish[t.Kind+":"+t.stremioID()]
	a.streamsMu.Unlock()
	// Reading the mount and writing the record happen after the answer.
	go a.usenet.noteList(ctx, t, streams, danish)()
}

// premeasureSearch is the film's search, paced past the indexer interval after
// each uncached search and asked again when a slow provider was still loading,
// so its uploads are not missed.
func (u *usenetService) premeasureSearch(ctx context.Context, t target) ([]streamEntry, error) {
	key := t.Kind + ":" + t.stremioID()
	searchOnce := func() ([]streamEntry, error) {
		return runPacedPremeasureSearch(ctx, func() ([]streamEntry, bool, error) {
			entries, err := u.searchEntries(ctx, t)
			return entries, err == nil && u.wasIncomplete(key), err
		})
	}
	entries, err := searchOnce()
	for again := 0; err == nil && again < 2 && u.wasIncomplete(key); again++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(premeasureIncompleteWait):
		}
		entries, err = searchOnce()
	}
	return entries, err
}

// playableDanish is a measured upload with Danish speech that every TV shows
// right (not Dolby Vision without an HDR10 fallback).
func playableDanish(r usenetRelease) bool {
	return isMeasured(r) && hasDanishAudio(r) && !needsDolbyVision(r)
}

// readyDanishEntry is a ready card of the list whose own file was measured
// with Danish speech and is still on the mount.
func (u *usenetService) readyDanishEntry(t target, entries []streamEntry) (streamEntry, bool) {
	for _, entry := range entries {
		if playableDanish(entry.release) && !isPackEntry(entry) && u.onMount(t, entry, false) {
			return entry, true
		}
	}
	return streamEntry{}, false
}

// onMount reports a ready entry whose prepared file is on the mount. With
// evict, a ready mark whose file is gone is dropped, so the upload is
// prepared again (the covered film stays listed until it is covered again).
func (u *usenetService) onMount(t target, entry streamEntry, evict bool) bool {
	if !entry.ready || isPackEntry(entry) {
		return false
	}
	if isSeasonPackEntry(entry) {
		// A saved season pack holding this episode.
		raw := u.readyPathFor(t, entry.release)
		return raw != "" && u.validPrepared(raw)
	}
	raw, ok := u.preparedFor(entry.release.Title)
	if ok && u.validPrepared(raw) {
		return true
	}
	if ok && evict {
		u.mu.Lock()
		if u.preparedTitles[normalizeReleaseTitle(entry.release.Title)] == raw {
			u.forgetPreparedSizeLocked(raw)
			delete(u.preparedTitles, normalizeReleaseTitle(entry.release.Title))
		}
		u.mu.Unlock()
	}
	return false
}

// waitOnMount gives a just-prepared file a moment to appear on the mount.
func (u *usenetService) waitOnMount(ctx context.Context, raw string) {
	deadline := time.Now().Add(premeasureVisibleWait)
	for !u.validPrepared(raw) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(premeasurePollDuration()):
		}
	}
}

// waitReadyDanish waits until the list has a ready card with measured
// Danish speech.
func (u *usenetService) waitReadyDanish(ctx context.Context, t target) bool {
	deadline := time.Now().Add(premeasureMeasureWaitDuration())
	for {
		if entries, err := u.searchEntries(ctx, t); err == nil {
			if _, ok := u.readyDanishEntry(t, entries); ok {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(premeasurePollDuration()):
		}
	}
}

// isPackEntry is a whole-series pack: never prepared to be measured
// (AltMount would register every season). A season pack is measured from
// one episode, whose languages are every episode's (upload rules).
func isPackEntry(entry streamEntry) bool {
	return multiSeasonTag.MatchString(entry.release.Title)
}

func isSeasonPackEntry(entry streamEntry) bool {
	return entry.release.value("release_scope") == "season_pack" || isSeasonPack(entry.release.Title)
}

// premeasureCandidate is an upload to prepare: id is the copy prepared
// (never a treasure-maps copy), again marks a measured Danish upload that is
// no longer ready, remeasure a ready upload that was never measured.
type premeasureCandidate struct {
	entry     streamEntry
	id        string
	again     bool
	remeasure bool
}

// backgroundSearch marks a search made by pre-measuring (rememberChoice).
type backgroundSearch struct{}

// pickPremeasureCandidate is the next upload to prepare: a measured Danish
// upload that is no longer ready, else the most promising unmeasured upload
// that is not ready (preparing a ready upload again would not measure it).
// tried holds the normalized names already tried.
func (u *usenetService) pickPremeasureCandidate(t target, entries []streamEntry, tried map[string]bool, danishOriginal bool) (premeasureCandidate, bool) {
	return u.pickPremeasureCandidateReserve(t, entries, tried, danishOriginal, true)
}

// pickCandidate reports whether a candidate exists, with or without the
// viewers' reserve of grabs.
func (u *usenetService) pickCandidate(t target, entries []streamEntry, tried map[string]bool, danishOriginal, reserve bool) bool {
	_, ok := u.pickPremeasureCandidateReserve(t, entries, tried, danishOriginal, reserve)
	return ok
}

func (u *usenetService) pickPremeasureCandidateReserve(t target, entries []streamEntry, tried map[string]bool, danishOriginal, reserve bool) (premeasureCandidate, bool) {
	usable := func(entry streamEntry) (string, bool) {
		r := entry.release
		if tried[normalizeReleaseTitle(r.Title)] || isPackEntry(entry) || fightPart(r.Title) > 1 {
			return "", false
		}
		return u.measurableCopy(t, r, reserve)
	}
	// own is the card's own copy when it may be prepared.
	own := func(entry streamEntry) bool {
		r := entry.release
		return !tried[normalizeReleaseTitle(r.Title)] && !isPackEntry(entry) && fightPart(r.Title) <= 1 && u.ownCopyUsable(r, reserve)
	}
	for _, entry := range entries {
		// Only the measured copy itself: another indexer's copy of the
		// name is another upload and is measured on its own.
		if own(entry) && playableDanish(entry.release) && !u.onMount(t, entry, true) {
			return premeasureCandidate{entry: entry, id: entry.release.ID, again: true}, true
		}
	}
	var best premeasureCandidate
	var bestKey [4]int
	found := false
	for position, entry := range entries {
		if isMeasured(entry.release) || u.onMount(t, entry, true) {
			continue
		}
		tier := premeasureTier(entry.release, danishOriginal)
		if tier == 0 {
			continue
		}
		id, ok := usable(entry)
		if !ok {
			continue
		}
		// A season pack before single episodes (one grab covers the
		// season), then resolution.
		packRank := 1
		if preferredPack(entry) {
			packRank = 0
		}
		key := [4]int{-tier, packRank, premeasureResolutionRank(entry.release), position}
		if !found || lessKey(key[:], bestKey[:]) {
			best, bestKey, found = premeasureCandidate{entry: entry, id: id}, key, true
		}
	}
	if found {
		return best, true
	}
	// Last: a promising upload that is ready but was never measured.
	for _, entry := range entries {
		if isMeasured(entry.release) || premeasureTier(entry.release, danishOriginal) == 0 || !u.onMount(t, entry, false) {
			continue
		}
		if own(entry) {
			return premeasureCandidate{entry: entry, id: entry.release.ID, remeasure: true}, true
		}
	}
	return best, false
}

// measurableCopy is the choice to prepare for a card: the copy of the same
// release whose indexer has the most grabs left, so an indexer with a small
// daily allowance is spared while another has plenty. A tie keeps the card's
// own copy. Another copy counts only when it was listed by the same search
// as the card (an older one may have expired) and its indexer is not
// switched off. Treasure-maps copies and (with reserve) copies of an indexer
// down to the viewers' reserve are never chosen. Without budgets it is the
// card's own copy, else the newest copy from tonight's search.
func (u *usenetService) measurableCopy(t target, r usenetRelease, reserve bool) (string, bool) {
	type copyOf struct {
		id, indexer string
		seen        time.Time
	}
	name := normalizeReleaseTitle(r.Title)
	var copies []copyOf
	u.mu.Lock()
	since := time.Now().Add(-choiceFreshFor)
	if own, ok := u.choices[r.ID]; ok && own.seenAt.Add(-sameSearchWindow).After(since) {
		since = own.seenAt.Add(-sameSearchWindow)
	}
	for id, info := range u.choices {
		if id != r.ID && info.target == t && normalizeReleaseTitle(info.title) == name && !skipMeasuring(info.indexer) &&
			!multiSeasonTag.MatchString(info.title) && releaseIDPattern.MatchString(id) && !u.blockedLocked(info.healthKey) &&
			info.seenAt.After(since) {
			copies = append(copies, copyOf{id: id, indexer: info.indexer, seen: info.seenAt})
		}
	}
	u.mu.Unlock()
	best, bestSpare, bestSeen, bestOwn := "", 0, time.Time{}, false
	if u.ownCopyUsable(r, reserve) {
		best, bestSpare, bestOwn = r.ID, u.grabsSpare(r.Indexer), true
	}
	for _, c := range copies {
		if reserve && u.grabsReserved(c.indexer) || u.indexerOff(c.indexer) {
			continue
		}
		spare := u.grabsSpare(c.indexer)
		if best == "" || spare > bestSpare || spare == bestSpare && !bestOwn && c.seen.After(bestSeen) {
			best, bestSpare, bestSeen, bestOwn = c.id, spare, c.seen, false
		}
	}
	return best, best != ""
}

// sameSearchWindow is how much earlier than the card another copy may have
// been listed and still count as the same search.
const sameSearchWindow = 10 * time.Second

// ownCopyUsable reports that the card's own copy may be prepared.
func (u *usenetService) ownCopyUsable(r usenetRelease, reserve bool) bool {
	return releaseIDPattern.MatchString(r.ID) && !skipMeasuring(r.Indexer) && !(reserve && u.grabsReserved(r.Indexer))
}

// readyUnmeasured counts promising uploads that are ready but were never
// measured (Media Manager could not read them).
func (u *usenetService) readyUnmeasured(t target, entries []streamEntry, danishOriginal bool) int {
	count := 0
	for _, entry := range entries {
		if !isMeasured(entry.release) && premeasureTier(entry.release, danishOriginal) > 0 && u.onMount(t, entry, false) {
			count++
		}
	}
	return count
}

// premeasureTier: 3 for an upload with reported Danish speech (or a Danish
// original), 2 for a NORDiC.ENG hint, 1 for a Danish name tag only, 0 for one
// that gives no reason to expect it. A season pack goes first within a tier.
func premeasureTier(r usenetRelease, danishOriginal bool) int {
	switch {
	case danishOriginal || hasDanishAudio(r):
		return 3
	case nordicEnglishTag.MatchString(r.Title):
		return 2
	case danishNameTag.MatchString(r.Title):
		return 1
	}
	return 0
}

// premeasureResolutionRank prefers 1080p, then 720p, then 2160p; a Dolby
// Vision name comes after the rest of its resolution.
func premeasureResolutionRank(r usenetRelease) int {
	rank := 6
	switch qualityFromFacts(r) {
	case "1080p":
		rank = 0
	case "720p":
		rank = 2
	case "2160p":
		rank = 4
	}
	if hasDolbyVision(r) {
		rank++
	}
	return rank
}

func lessKey(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// premeasureMissingReason says, in Danish for the owner, why a film still has
// no ready upload with Danish speech.
func premeasureMissingReason(entries []streamEntry, attempts []premeasureAttempt, readyUnmeasured int) string {
	if len(entries) == 0 {
		return "Ingen udgaver fundet hos indexerne"
	}
	noDanish, dolbyVision, failed, notMeasured, other := 0, 0, 0, 0, 0
	for _, attempt := range attempts {
		switch {
		case attempt.Result == attemptNoDanish:
			noDanish++
		case attempt.Result == attemptDanishDV:
			dolbyVision++
		case attempt.Result == attemptNotMeasured:
			notMeasured++
		case strings.HasPrefix(attempt.Result, attemptFailedPrefix):
			failed++
		default:
			other++
		}
	}
	if len(attempts) == 0 && readyUnmeasured > 0 {
		return fmt.Sprintf("%d lovende udgave(r) er klar, men kunne ikke måles", readyUnmeasured)
	}
	if len(attempts) == 0 {
		return fmt.Sprintf("Ingen af de %d udgaver tyder på dansk tale (hverken navn eller indexer)", len(entries))
	}
	var parts []string
	if noDanish > 0 {
		parts = append(parts, fmt.Sprintf("%d uden dansk tale", noDanish))
	}
	if dolbyVision > 0 {
		parts = append(parts, fmt.Sprintf("%d med dansk tale, men kun i Dolby Vision uden HDR10-reserve", dolbyVision))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke klargøres", failed))
	}
	if notMeasured > 0 {
		parts = append(parts, fmt.Sprintf("%d kunne ikke måles", notMeasured))
	}
	if other > 0 {
		parts = append(parts, fmt.Sprintf("%d med dansk tale blev ikke klar", other))
	}
	if len(attempts) == 1 && attempts[0].Explored {
		return fmt.Sprintf("Ingen af de %d udgaver tyder på dansk tale; den mest sandsynlige blev målt: %s", len(entries), strings.Join(parts, ", "))
	}
	return fmt.Sprintf("Alle %d lovende udgaver prøvet: %s", len(attempts), strings.Join(parts, ", "))
}

// premeasurePrepare prepares exactly this choice, like measuring a list does
// (measureOne): never another release instead.
func (u *usenetService) premeasurePrepare(ctx context.Context, id string) (string, error) {
	if u.a != nil && !u.a.waitForPlaybackShield(ctx, time.Time{}) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", context.Canceled
	}
	work, cancel := context.WithTimeout(ctx, prewarmTimeout)
	defer cancel()
	info := u.choice(id)
	raw, err := u.prepare(work, id)
	if err != nil {
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		return "", err
	}
	u.rememberReady(info, raw)
	u.markReleaseHealthy(info.healthKey)
	return raw, nil
}

// waitMeasured waits until Media Manager has stored the measurement of the
// upload just prepared and returns it as the list now shows it.
func (u *usenetService) waitMeasured(ctx context.Context, t target, title string) (usenetRelease, bool) {
	deadline := time.Now().Add(premeasureMeasureWaitDuration())
	name := normalizeReleaseTitle(title)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return usenetRelease{}, false
		case <-time.After(premeasurePollDuration()):
		}
		entries, err := u.searchEntries(ctx, t)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if normalizeReleaseTitle(entry.release.Title) == name && isMeasured(entry.release) {
				return entry.release, true
			}
		}
	}
	return usenetRelease{}, false
}

// premeasureNightEndsAt is the hour (Danish time) when the coming night is
// over: a run before it is the coming night ("i nat"), not the next day.
const premeasureNightEndsAt = 6

// PremeasureDay says which day the owner should expect the next night run.
// The website turns these codes into "i nat", "i dag" and "i morgen".
type PremeasureDay string

const (
	// PremeasureTonight is the coming night: a run before 06:00 that is less
	// than a day away.
	PremeasureTonight PremeasureDay = "tonight"
	// PremeasureToday is later on the same Danish day.
	PremeasureToday PremeasureDay = "today"
	// PremeasureTomorrow is tomorrow, after the coming night.
	PremeasureTomorrow PremeasureDay = "tomorrow"
)

// PremeasureRunInput is what the next-run answer needs from the last night
// run: when it finished, whether one is running, and how many titles it left
// for the next one.
type PremeasureRunInput struct {
	Finished time.Time
	Running  bool
	// Counted is true once a night run has counted the catalog; without it
	// Waiting and WaitingPersonal are unknown and stay out of the answer.
	Counted         bool
	Waiting         int
	WaitingPersonal int
}

// PremeasureSchedule answers the owner's practical question about the night
// run: when the next one happens and how much is queued for it. It only reads:
// it never moves the schedule and never starts a run.
type PremeasureSchedule struct {
	// At is the next run in Danish time (Europe/Copenhagen).
	At   time.Time     `json:"at"`
	Time string        `json:"time"`
	Day  PremeasureDay `json:"day"`
	// Waiting is how many titles the next run still has to find a ready
	// Danish upload for, and WaitingPersonal how many of those are on Min
	// liste or in a series someone is watching.
	Waiting         *int `json:"waiting,omitempty"`
	WaitingPersonal *int `json:"waiting_personal,omitempty"`
	// DeferredByShield is true while the Playback Shield holds a run that is
	// already due because viewers are streaming, and DeferredStreams is how
	// many are watching.
	DeferredByShield bool `json:"deferred_by_shield"`
	DeferredStreams  int  `json:"deferred_streams,omitempty"`
}

// NextPremeasureSchedule describes the next night run of a profile whose
// configured time is at (HH:MM Danish time). now is the current moment; the
// answer never points at a time in the past.
func NextPremeasureSchedule(now time.Time, at string, run PremeasureRunInput, shield PlaybackShieldStatus) *PremeasureSchedule {
	at = strings.TrimSpace(at)
	if !premeasureClock.MatchString(at) {
		return nil
	}
	danish := now.In(copenhagen)
	when := nextPremeasure(danish, at)
	if when.IsZero() {
		return nil
	}
	when = when.In(copenhagen)
	if !when.After(danish) {
		// The configured minute is the current one; the next run is the one
		// after it, never a time that has already passed.
		when = when.AddDate(0, 0, 1)
	}
	schedule := &PremeasureSchedule{At: when, Time: when.Format("15:04"), Day: premeasureDayOf(danish, when)}
	if run.Counted {
		waiting, personal := run.Waiting, run.WaitingPersonal
		if waiting < 0 {
			waiting = 0
		}
		if personal < 0 {
			personal = 0
		}
		if personal > waiting {
			personal = waiting
		}
		schedule.Waiting, schedule.WaitingPersonal = &waiting, &personal
	}
	// The occurrence a day earlier than the next one has passed without a run
	// finishing, no run is in flight and someone is streaming: the Playback
	// Shield is holding it.
	if !run.Running && shield.Enabled && shield.LiveStreams > 0 {
		if due := when.AddDate(0, 0, -1); !danish.Before(due) && due.After(run.Finished) {
			schedule.DeferredByShield, schedule.DeferredStreams = true, shield.LiveStreams
		}
	}
	return schedule
}

// premeasureDayOf says whether when (Danish time) is the coming night, later
// today or tomorrow, counted from now.
func premeasureDayOf(now, when time.Time) PremeasureDay {
	if when.Format("2006-01-02") == now.Format("2006-01-02") {
		if when.Hour() < premeasureNightEndsAt {
			return PremeasureTonight
		}
		return PremeasureToday
	}
	if when.Hour() < premeasureNightEndsAt {
		return PremeasureTonight
	}
	return PremeasureTomorrow
}
