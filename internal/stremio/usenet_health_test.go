package stremio

import (
	"testing"
	"time"
)

const (
	healthFallbackID      = "22222222-2222-4222-8222-222222222222"
	healthHealthyAltID    = "33333333-3333-4333-8333-333333333333"
	healthDeadAltID       = "44444444-4444-4444-8444-444444444444"
	healthDeterministicID = "55555555-5555-4555-8555-555555555555"
)

func newHealthTestAddon(t *testing.T) *addon {
	t.Helper()
	return newAddon(config{UsenetEnabled: true, UsenetStateDir: t.TempDir()}, nil, cinemeta{})
}

func healthTestChoice(indexer, title, resolution string, rank int) choiceInfo {
	return choiceInfo{
		resolution: resolution,
		media:      "movie:tt0133093",
		target:     target{Kind: "movie", IMDb: "tt0133093"},
		indexer:    indexer,
		title:      title,
		evidence:   "Indexer reported",
		year:       1999,
		healthKey:  healthKey(indexer, title, "100", "grp"),
		rank:       rank,
		listID:     "list-1",
		seenAt:     time.Now(),
	}
}

func TestUsenetHealthMissingArticlesHiddenAndSkippedInFallback(t *testing.T) {
	a := newHealthTestAddon(t)
	selected := healthTestChoice("IdxA", "The.Matrix.1999.1080p-GRP", "1080p", 1)
	dead := healthTestChoice("IdxB", selected.title, "1080p", 1)
	healthy := healthTestChoice("IdxC", selected.title, "1080p", 1)

	a.usenet.choices[choiceID] = selected
	a.usenet.choices[healthFallbackID] = dead
	a.usenet.choices[healthHealthyAltID] = healthy

	a.usenet.markReleaseDead(dead.healthKey, dead.indexer, dead.title)
	if !a.usenet.isBlocked(dead.healthKey) {
		t.Fatal("release with missing articles was not hidden")
	}
	// A successful NZB probe must not resurrect a release whose articles are gone.
	a.usenet.markReleaseHealthy(dead.healthKey)
	if !a.usenet.isBlocked(dead.healthKey) {
		t.Fatal("missing-articles release reappeared after a healthy probe")
	}

	gotID, got, ok := a.usenet.alternateChoice(choiceID, false)
	if !ok || gotID != healthHealthyAltID || got.indexer != "IdxC" {
		t.Fatalf("alternateChoice = (%q, %+v, %v), want healthy copy %q", gotID, got, ok, healthHealthyAltID)
	}
}

func TestUsenetPrepareOutcomeHidesMissingArticles(t *testing.T) {
	a := newHealthTestAddon(t)
	selected := healthTestChoice("IdxA", "The.Matrix.1999.1080p-GRP", "1080p", 1)
	a.usenet.choices[choiceID] = selected

	a.usenet.recordPrepareOutcome(choiceID, errDeadRelease)
	if !a.usenet.isBlocked(selected.healthKey) {
		t.Fatal("definitive missing-articles failure did not hide the release")
	}
}

func TestUsenetFallbackOfferedWhenPrimaryFails(t *testing.T) {
	a := newHealthTestAddon(t)
	selected := healthTestChoice("IdxA", "The.Matrix.1999.1080p-Main", "1080p", 1)
	fallback := healthTestChoice("IdxB", "The.Matrix.1999.1080p-Alt", "1080p", 2)
	fallback.listID = selected.listID
	fallback.seenAt = selected.seenAt

	a.usenet.choices[choiceID] = selected
	a.usenet.choices[healthFallbackID] = fallback

	a.usenet.recordPrepareOutcome(choiceID, errDeadRelease)
	if !safePreparationFailure(errDeadRelease) {
		t.Fatal("missing-articles failure should allow one fallback attempt")
	}

	gotID, got, ok := a.usenet.alternateChoice(choiceID, true)
	if !ok || gotID != healthFallbackID || got.indexer != "IdxB" {
		t.Fatalf("alternateChoice after primary failure = (%q, %+v, %v), want fallback %q", gotID, got, ok, healthFallbackID)
	}
}

func TestUsenetFallbackSkipsDeadHigherRankedRelease(t *testing.T) {
	a := newHealthTestAddon(t)
	selected := healthTestChoice("IdxA", "The.Matrix.1999.1080p-Main", "1080p", 1)
	deadAlt := healthTestChoice("IdxB", "The.Matrix.1999.1080p-DeadAlt", "1080p", 2)
	healthyAlt := healthTestChoice("IdxD", "The.Matrix.1999.1080p-HealthyAlt", "1080p", 3)
	deadAlt.listID = selected.listID
	deadAlt.seenAt = selected.seenAt
	healthyAlt.listID = selected.listID
	healthyAlt.seenAt = selected.seenAt

	a.usenet.choices[choiceID] = selected
	a.usenet.choices[healthDeadAltID] = deadAlt
	a.usenet.choices[healthHealthyAltID] = healthyAlt

	a.usenet.markReleaseDead(deadAlt.healthKey, deadAlt.indexer, deadAlt.title)

	gotID, got, ok := a.usenet.alternateChoice(choiceID, true)
	if !ok || gotID != healthHealthyAltID || got.indexer != "IdxD" {
		t.Fatalf("alternateChoice = (%q, %+v, %v), want healthy fallback %q", gotID, got, ok, healthHealthyAltID)
	}
}

func TestUsenetFallbackDecisionIsDeterministic(t *testing.T) {
	a := newHealthTestAddon(t)
	now := time.Now()
	selected := healthTestChoice("IdxA", "The.Matrix.1999.1080p-Main", "1080p", 1)
	selected.seenAt = now
	a.usenet.choices[choiceID] = selected

	indexers := []string{"IdxB", "IdxC", "IdxD"}
	ids := []string{healthFallbackID, healthHealthyAltID, healthDeadAltID}
	for index, indexer := range indexers {
		candidate := healthTestChoice(indexer, "The.Matrix.1999.1080p-Alt"+indexer, "1080p", 2)
		candidate.listID = selected.listID
		candidate.seenAt = now
		a.usenet.choices[ids[index]] = candidate
	}

	firstID, first, ok := a.usenet.alternateChoice(choiceID, true)
	if !ok {
		t.Fatal("expected a fallback decision")
	}
	for range 50 {
		gotID, got, ok := a.usenet.alternateChoice(choiceID, true)
		if !ok || gotID != firstID || got.indexer != first.indexer {
			t.Fatalf("non-deterministic fallback: got (%q, %+v, %v), want (%q, %+v)", gotID, got, ok, firstID, first)
		}
	}
}

func TestUsenetCompletenessDecisionIsStable(t *testing.T) {
	a := newHealthTestAddon(t)
	target := target{Kind: "series", IMDb: "tt7631058", Season: 1, Episode: 4}
	key := target.Kind + ":" + target.stremioID()

	a.usenet.noteCompleteness(target, []sourceProvider{
		{Name: "slow", State: "deferred"},
		{Name: "budget", State: "budget_exhausted"},
	})
	if !a.usenet.wasIncomplete(key) || !a.usenet.wasLimited(key) || a.usenet.providerLimitFor(key) != budgetLimit {
		t.Fatalf("incomplete=%v limited=%v priority=%v", a.usenet.wasIncomplete(key), a.usenet.wasLimited(key), a.usenet.providerLimitFor(key))
	}

	a.usenet.noteCompleteness(target, []sourceProvider{
		{Name: "budget", State: "budget_exhausted"},
		{Name: "down", State: "unavailable"},
	})
	if a.usenet.wasIncomplete(key) || a.usenet.providerLimitFor(key) != unavailableLimit {
		t.Fatalf("unavailable must dominate: incomplete=%v priority=%v", a.usenet.wasIncomplete(key), a.usenet.providerLimitFor(key))
	}

	for range 20 {
		if !a.usenet.wasLimited(key) || a.usenet.providerLimitFor(key) != unavailableLimit {
			t.Fatal("completeness decision changed for the same input")
		}
	}

	a.usenet.noteCompleteness(target, []sourceProvider{{Name: "ok", State: "complete"}})
	if a.usenet.wasIncomplete(key) || a.usenet.wasLimited(key) {
		t.Fatalf("complete search left stale flags: incomplete=%v limited=%v", a.usenet.wasIncomplete(key), a.usenet.wasLimited(key))
	}
}
