package stremio

import (
	"context"
	"time"
)

// reliabilityCacheTTL keeps measured group reliability cheap during live
// stream lists; the data changes only when new uploads are measured.
const (
	reliabilityCacheTTL   = 5 * time.Minute
	reliabilityFailureTTL = 30 * time.Second
)

// releaseGroupReliabilityBackend is the optional lightweight query a store
// can offer; older/test backends fall back to MeasurementInsights.
type releaseGroupReliabilityBackend interface {
	ReleaseGroupReliability(ctx context.Context) ([]ReleaseGroupReliability, error)
}

// loadReliabilityRanks returns normalized release group -> rank (+1 prefer,
// -1 demote). Missing backend or insufficient data leaves the map nil and
// keeps the existing order. Concurrent misses share one read, and a failed
// refresh keeps the last successful ranks.
func (a *addon) loadReliabilityRanks(ctx context.Context) map[string]int {
	if a == nil || a.insights == nil {
		return nil
	}
	a.reliabilityMu.Lock()
	if a.reliabilityLoaded && time.Since(a.reliabilityAt) < reliabilityCacheTTL {
		ranks := a.reliabilityRanks
		a.reliabilityMu.Unlock()
		return ranks
	}
	if a.reliabilityLoading {
		wait := a.reliabilityWait
		a.reliabilityMu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-wait:
			a.reliabilityMu.Lock()
			ranks := a.reliabilityRanks
			a.reliabilityMu.Unlock()
			return ranks
		}
	}
	a.reliabilityLoading = true
	wait := make(chan struct{})
	a.reliabilityWait = wait
	stale := a.reliabilityRanks
	a.reliabilityMu.Unlock()

	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	groups, err := readReliabilityGroups(readCtx, a.insights)
	ranks := map[string]int{}
	if err == nil {
		for _, group := range groups {
			name := normalizeExploreGroup(group.Name)
			if name == "" || group.Rank == 0 {
				continue
			}
			ranks[name] = group.Rank
		}
	}

	a.reliabilityMu.Lock()
	if err != nil {
		logf("could not load release group reliability: %v", err)
		if stale != nil {
			ranks = stale
			a.reliabilityAt = time.Now().Add(-reliabilityCacheTTL + reliabilityFailureTTL)
		} else {
			ranks = nil
			a.reliabilityAt = time.Now().Add(-reliabilityCacheTTL + reliabilityFailureTTL)
		}
	} else {
		a.reliabilityAt = time.Now()
	}
	a.reliabilityRanks = ranks
	a.reliabilityLoaded = true
	a.reliabilityLoading = false
	a.reliabilityWait = nil
	close(wait)
	a.reliabilityMu.Unlock()
	return ranks
}

func readReliabilityGroups(ctx context.Context, backend MeasurementInsightsBackend) ([]ReleaseGroupReliability, error) {
	if lightweight, ok := backend.(releaseGroupReliabilityBackend); ok {
		return lightweight.ReleaseGroupReliability(ctx)
	}
	insights, err := backend.MeasurementInsights(ctx)
	if err != nil {
		return nil, err
	}
	return insights.Reliability, nil
}

func reliabilityRankFor(ranks map[string]int, title string) int {
	if len(ranks) == 0 {
		return 0
	}
	name := exploreReleaseGroup(title)
	if name == "" {
		return 0
	}
	return ranks[name]
}
