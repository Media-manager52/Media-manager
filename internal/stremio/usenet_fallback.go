package stremio

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Only display metadata is stored here; no provider URL or credential leaves MM.
type storedChoiceInfo struct {
	Resolution       string `json:"resolution,omitempty"`
	NeedsDolbyVision bool   `json:"needs_dolby_vision,omitempty"`
	Indexer          string `json:"indexer"`
	Release          string `json:"release"`
	Title            string `json:"title"`
	Evidence         string `json:"evidence,omitempty"`
	Size             int64  `json:"size,omitempty"`
	HealthKey        string `json:"health_key,omitempty"`
	Year             int    `json:"year"`
	SeasonPack       bool   `json:"season_pack,omitempty"`
	DanishAudio      bool   `json:"danish_audio,omitempty"`
	// The measured upload a card described: after a restart the card still
	// plays that upload, not another copy with the same name.
	Measured     bool   `json:"measured,omitempty"`
	MeasuredPath string `json:"measured_path,omitempty"`
}

func storeChoice(info choiceInfo) *storedChoiceInfo {
	return &storedChoiceInfo{
		Resolution: info.resolution, NeedsDolbyVision: info.needsDolbyVision,
		Indexer: info.indexer, Release: info.title, Title: info.displayTitle,
		Evidence: info.evidence, Size: info.size, HealthKey: info.healthKey, Year: info.year,
		SeasonPack: info.seasonPack, DanishAudio: info.danishAudio,
		Measured: info.measured, MeasuredPath: info.measuredPath,
	}
}

func (saved storedChoiceInfo) choice(t target) choiceInfo {
	return choiceInfo{
		resolution: saved.Resolution, needsDolbyVision: saved.NeedsDolbyVision,
		media: t.Kind + ":" + t.IMDb, target: t, indexer: saved.Indexer,
		title: saved.Release, displayTitle: saved.Title, evidence: saved.Evidence,
		size: saved.Size, healthKey: saved.HealthKey, year: saved.Year,
		seasonPack: saved.SeasonPack, danishAudio: saved.DanishAudio,
		measured: saved.Measured, measuredPath: saved.MeasuredPath,
	}
}

type prepareFailure struct {
	skipBlock bool
	message   string
	safe      bool
}

func (e *prepareFailure) Error() string { return e.message }
func safePreparationFailure(err error) bool {
	var failure *prepareFailure
	return errors.Is(err, errDeadRelease) || errors.As(err, &failure) && failure.safe
}

// Older persisted choices have only a release name.
func (info choiceInfo) picture() string {
	if info.resolution != "" {
		return info.resolution
	}
	return qualityFromFacts(usenetRelease{Title: info.title})
}

// An explicit HD/SD choice is also a ceiling for automatic retries. An
// unknown replacement cannot demonstrate that it fits.
func fitsResolution(selected, candidate string) bool {
	limit := resolutionRank(selected)
	if limit == 0 || selected == "2160p" {
		return true
	}
	rank := resolutionRank(candidate)
	return rank > 0 && rank <= limit
}

// A replacement never brings Dolby Vision without an HDR10 fallback to a
// viewer who chose a file every TV shows right.
func samePlaybackTarget(selected, candidate choiceInfo) bool {
	return selected.target.Kind != "" && selected.target.IMDb != "" && selected.target == candidate.target &&
		selected.year > 0 && selected.year == candidate.year &&
		(!selected.danishAudio || candidate.danishAudio) &&
		(selected.needsDolbyVision || !candidate.needsDolbyVision) &&
		fitsResolution(selected.picture(), candidate.picture())
}

// One alternative only. First choice: the same release from another
// provider. When the failure was definitive (missing articles, or the indexer
// could not deliver) and no copy of the same release exists, the next release
// for the exact same movie/episode in the order the viewer saw, never with
// weaker Danish subtitle evidence or without Danish audio the viewer had. A
// user can still choose any other listed release manually.
func (u *usenetService) alternateChoice(id string, otherReleases bool) (string, choiceInfo, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	selected, ok := u.choices[id]
	if !ok {
		return "", choiceInfo{}, false
	}
	var ids []string
	for candidateID, candidate := range u.choices {
		if candidateID == id || candidate.indexer == selected.indexer || !samePlaybackTarget(selected, candidate) || normalizeReleaseTitle(candidate.title) != normalizeReleaseTitle(selected.title) || u.blockedLocked(candidate.healthKey) ||
			releaseBannedFor(selected.target, candidate.title) || releaseFailedFor(selected.target, candidate.title) {
			continue
		}
		if !candidate.seenAt.IsZero() && time.Since(candidate.seenAt) > choiceFreshFor {
			continue
		}
		if subtitleEvidenceRank(candidate.evidence) < subtitleEvidenceRank(selected.evidence) {
			continue
		}
		ids = append(ids, candidateID)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := u.choices[ids[i]], u.choices[ids[j]]
		if a, b := subtitleEvidenceRank(left.evidence), subtitleEvidenceRank(right.evidence); a != b {
			return a > b
		}
		if left.indexer != right.indexer {
			return left.indexer < right.indexer
		}
		return ids[i] < ids[j]
	})
	if len(ids) == 0 && otherReleases {
		ids = u.nextReleasesLocked(id, selected)
	}
	if len(ids) == 0 {
		return "", choiceInfo{}, false
	}
	return ids[0], u.choices[ids[0]], true
}

// nextReleasesLocked lists other releases of the same target that were shown
// in the same stream list, best first (the viewer's order).
func (u *usenetService) nextReleasesLocked(id string, selected choiceInfo) []string {
	wantSubtitles := subtitleEvidenceRank(selected.evidence)
	wantPart := fightPart(selected.title)
	var ids []string
	for candidateID, candidate := range u.choices {
		if candidateID == id || candidate.listID != selected.listID || candidate.rank == 0 || !samePlaybackTarget(selected, candidate) || u.blockedLocked(candidate.healthKey) ||
			releaseBannedFor(selected.target, candidate.title) || releaseFailedFor(selected.target, candidate.title) {
			continue
		}
		// Only cards of the list the viewer is looking at (Media Manager's
		// choices expire), never a card above the one they chose (they may have
		// skipped it on purpose), and never another part of a fight night.
		if time.Since(candidate.seenAt) > choiceFreshFor || selected.rank > 0 && candidate.rank <= selected.rank || fightPart(candidate.title) != wantPart {
			continue
		}
		if normalizeReleaseTitle(candidate.title) == normalizeReleaseTitle(selected.title) || multiSeasonTag.MatchString(candidate.title) {
			continue
		}
		if subtitleEvidenceRank(candidate.evidence) < wantSubtitles {
			continue
		}
		ids = append(ids, candidateID)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := u.choices[ids[i]], u.choices[ids[j]]
		if left.rank != right.rank {
			return left.rank < right.rank
		}
		if !left.seenAt.Equal(right.seenAt) {
			return left.seenAt.After(right.seenAt)
		}
		return ids[i] < ids[j]
	})
	return ids
}

func (u *usenetService) bindReadyChoice(id, raw string, info choiceInfo) error {
	if err := u.persistReadyChoice(id, raw, info.target, info); err != nil {
		return err
	}
	u.mu.Lock()
	u.choices[id] = info
	u.mu.Unlock()
	return nil
}

// A failed retrieval cannot have uploaded anything. Dead-release answers are
// also definitive. Timeouts, cancellations and ambiguous submissions never
// start another preparation.
func (u *usenetService) tryFallback(ctx context.Context, id string, primaryErr error) (string, choiceInfo, bool) {
	if ctx.Err() != nil {
		return "", choiceInfo{}, false
	}
	seen := map[string]bool{}
	for range 8 {
		raw, info, ok := u.fallback(id)
		if !ok || seen[raw] {
			break
		}
		seen[raw] = true
		if !u.validPrepared(raw) {
			u.evictPrepared(info.title)
			continue
		}
		if u.sourceUnhealthy(ctx, raw) {
			logf("Skipping unhealthy prepared fallback %s from %s", info.title, info.indexer)
			u.hideUnhealthyFile(raw, info)
			continue
		}
		if u.bindReadyChoice(id, raw, info) == nil {
			return raw, info, true
		}
		return "", choiceInfo{}, false
	}
	if !safePreparationFailure(primaryErr) {
		return "", choiceInfo{}, false
	}
	// Another request (a background preparation, or the player's previous
	// try) already bound a working replacement to this card: use it rather
	// than walking on to a third release.
	if raw, info, ok := u.boundReplacement(id); ok {
		if !u.sourceUnhealthy(ctx, raw) {
			return raw, info, true
		}
		u.markUnhealthyChoice(id, raw, info)
	}
	// tryFallback only gets here for a definitive failure (safePreparationFailure),
	// so another release of the same target is worth its one attempt.
	other, info, ok := u.alternateChoice(id, true)
	if !ok {
		return "", choiceInfo{}, false
	}
	reserved, existing := u.reserveFallback(id, other)
	if !reserved {
		if existing == "" {
			return "", choiceInfo{}, false
		}
		other = existing
		info = u.choice(other)
		selected := u.choice(id)
		if !samePlaybackTarget(selected, info) || subtitleEvidenceRank(info.evidence) < subtitleEvidenceRank(selected.evidence) {
			return "", choiceInfo{}, false
		}
	}
	raw, err := u.prepare(ctx, other)
	if err != nil {
		return "", choiceInfo{}, false
	}
	if u.sourceUnhealthy(ctx, raw) {
		logf("Fallback release %s from %s is unhealthy; not serving it", info.title, info.indexer)
		u.markUnhealthyChoice(other, raw, info)
		return "", choiceInfo{}, false
	}
	if info.seasonPack {
		u.rememberPack(info, raw)
	}
	if u.bindReadyChoice(id, raw, info) != nil {
		return "", choiceInfo{}, false
	}
	if !info.seasonPack {
		u.rememberPrepared(raw, info.title)
	}
	return raw, info, true
}

// Persist the single reserve attempt before any new retrieval. Repeated player
// retries and process restarts cannot walk the remaining provider list. When
// another concurrent request already reserved a fallback attempt, its choice ID
// is returned so the caller can await the same preparation.
func (u *usenetService) reserveFallback(id, other string) (bool, string) {
	u.mu.Lock()
	original := u.streams[id]
	if original == nil {
		u.mu.Unlock()
		return false, ""
	}
	if original.FallbackAttempt != "" {
		u.mu.Unlock()
		return false, original.FallbackAttempt
	}
	select {
	case <-original.done:
	default:
		u.mu.Unlock()
		return false, ""
	}
	next := *original
	next.FallbackAttempt = other
	u.streams[id] = &next
	pending := u.queueRecordLocked(id, &next)
	u.mu.Unlock()
	if u.writeRecord(pending) != nil {
		u.mu.Lock()
		if u.streams[id] == &next {
			u.streams[id] = original
		}
		u.mu.Unlock()
		return false, ""
	}
	return true, other
}

// choiceFreshFor matches Media Manager's stream-list expiry: older choices
// can no longer be prepared.
const choiceFreshFor = 6 * time.Hour

// boundReplacement returns the working release already bound to id after its
// own release failed.
func (u *usenetService) boundReplacement(id string) (string, choiceInfo, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	current := u.streams[id]
	if current == nil || current.URL == "" || current.Error != "" {
		return "", choiceInfo{}, false
	}
	select {
	case <-current.done:
	default:
		return "", choiceInfo{}, false
	}
	return current.URL, u.choices[id], true
}
