package stremio

import (
	"context"
	"errors"
	"sort"
)

// Only display metadata is stored here; no provider URL or credential leaves MM.
type storedChoiceInfo struct {
	Indexer     string `json:"indexer"`
	Release     string `json:"release"`
	Title       string `json:"title"`
	Evidence    string `json:"evidence,omitempty"`
	Size        int64  `json:"size,omitempty"`
	HealthKey   string `json:"health_key,omitempty"`
	Year        int    `json:"year"`
	SeasonPack  bool   `json:"season_pack,omitempty"`
	DanishAudio bool   `json:"danish_audio,omitempty"`
}

func storeChoice(info choiceInfo) *storedChoiceInfo {
	return &storedChoiceInfo{info.indexer, info.title, info.displayTitle, info.evidence, info.size, info.healthKey, info.year, info.seasonPack, info.danishAudio}
}
func (saved storedChoiceInfo) choice(t target) choiceInfo {
	return choiceInfo{media: t.Kind + ":" + t.IMDb, indexer: saved.Indexer, title: saved.Release, displayTitle: saved.Title, evidence: saved.Evidence, size: saved.Size, healthKey: saved.HealthKey, year: saved.Year, target: t, seasonPack: saved.SeasonPack, danishAudio: saved.DanishAudio}
}

type prepareFailure struct {
	message string
	safe    bool
}

func (e *prepareFailure) Error() string { return e.message }
func safePreparationFailure(err error) bool {
	var failure *prepareFailure
	return errors.Is(err, errDeadRelease) || errors.As(err, &failure) && failure.safe
}

func samePlaybackTarget(selected, candidate choiceInfo) bool {
	return selected.target.Kind != "" && selected.target.IMDb != "" && selected.target == candidate.target && selected.year > 0 && selected.year == candidate.year && (!selected.danishAudio || candidate.danishAudio)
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
		if candidateID == id || candidate.indexer == selected.indexer || !samePlaybackTarget(selected, candidate) || normalizeReleaseTitle(candidate.title) != normalizeReleaseTitle(selected.title) || u.blockedLocked(candidate.healthKey) {
			continue
		}
		if danishSubtitleEvidence(selected.evidence) && !danishSubtitleEvidence(candidate.evidence) {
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
	var ids []string
	for candidateID, candidate := range u.choices {
		if candidateID == id || candidate.rank == 0 || !samePlaybackTarget(selected, candidate) || u.blockedLocked(candidate.healthKey) {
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
	if raw, info, ok := u.fallback(id); ok && u.validPrepared(raw) {
		if u.bindReadyChoice(id, raw, info) == nil {
			return raw, info, true
		}
		return "", choiceInfo{}, false
	}
	if !safePreparationFailure(primaryErr) {
		return "", choiceInfo{}, false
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
	}
	raw, err := u.prepare(ctx, other)
	if err != nil {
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
	defer u.mu.Unlock()
	original := u.streams[id]
	if original == nil {
		return false, ""
	}
	if original.FallbackAttempt != "" {
		return false, original.FallbackAttempt
	}
	select {
	case <-original.done:
	default:
		return false, ""
	}
	next := *original
	next.FallbackAttempt = other
	if u.save(id, &next) != nil {
		return false, ""
	}
	u.streams[id] = &next
	return true, other
}
