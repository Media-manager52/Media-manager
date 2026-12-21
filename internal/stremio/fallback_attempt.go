package stremio

import (
	"context"
)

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
	reserved, existing := u.reserveFallback(ctx, id, other)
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
		if safePreparationFailure(err) {
			u.consumeFallback(id, other)
		}
		return "", choiceInfo{}, false
	}
	if u.sourceUnhealthy(ctx, raw) {
		logf("Fallback release %s from %s is unhealthy; not serving it", info.title, info.indexer)
		u.markUnhealthyChoice(other, raw, info)
		u.hideCorruptedUpload(raw, info)
		u.consumeFallback(id, other)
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
