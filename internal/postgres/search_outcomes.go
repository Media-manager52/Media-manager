package postgres

import (
	"crypto/sha256"
	"encoding/hex"
	"uuid"

	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/workflows"
)

func searchRunComplete(outcomes []SearchIndexerOutcome) bool {
	if len(outcomes) == 0 {
		return false
	}
	for _, outcome := range outcomes {
		if outcome.State != "succeeded" {
			return false
		}
	}
	return true
}

// selectRankedCandidate chooses the release a search should act on and the
// workflow state it should land in. Ranking puts eligible releases first, so
// the first two passes consider them in score order:
//
//  1. eligible, never attempted, and first observed after the round's novelty
//     cutoff (a reopened round waits for new posts first);
//  2. eligible and never attempted, even when it predates the cutoff, because
//     attempted and excluded releases are already disqualified and stranding a
//     known eligible candidate only parks the workflow as held forever.
//
// With no selectable candidate the search lands on held when any candidate
// failed required evidence, and waiting otherwise.
func selectRankedCandidate(
	ranked []releases.Evaluation,
	attempted func(releases.Evaluation) (bool, error),
	novel func(releases.Evaluation) bool,
) (*releases.Evaluation, workflows.State, error) {
	for pass := 0; pass < 2; pass++ {
		for i := range ranked {
			if ranked[i].Verdict != releases.VerdictEligible {
				continue
			}
			alreadyAttempted, err := attempted(ranked[i])
			if err != nil {
				return nil, workflows.StateWaiting, err
			}
			if alreadyAttempted {
				continue
			}
			if pass == 0 && !novel(ranked[i]) {
				continue
			}
			return &ranked[i], workflows.StateCandidateSelected, nil
		}
	}
	for i := range ranked {
		if ranked[i].Verdict == releases.VerdictHeld {
			return nil, workflows.StateHeld, nil
		}
	}
	return nil, workflows.StateWaiting, nil
}

func validSearchIndexerOutcomes(indexers []Integration, outcomes []SearchIndexerOutcome) bool {
	if len(indexers) == 0 || len(indexers) != len(outcomes) {
		return false
	}
	planned := make(map[uuid.UUID]bool, len(indexers))
	for _, integration := range indexers {
		if integration.ID == (uuid.UUID{}) || planned[integration.ID] {
			return false
		}
		planned[integration.ID] = true
	}
	seen := make(map[uuid.UUID]bool, len(outcomes))
	for _, outcome := range outcomes {
		if !planned[outcome.IndexerInstanceID] || seen[outcome.IndexerInstanceID] {
			return false
		}
		switch outcome.State {
		case "succeeded", "deferred", "failed":
		default:
			return false
		}
		seen[outcome.IndexerInstanceID] = true
	}
	return true
}

func sha256Bytes(value []byte) []byte        { digest := sha256.Sum256(value); return digest[:] }
func decodeHex(value string) ([]byte, error) { return hex.DecodeString(value) }
