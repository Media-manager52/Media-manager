package acquisition

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
)

// Filter copies the slices: refreshing a viewer's budget must never mutate a
// cached result that another request is reading concurrently.
// filterBrowseGrabBudgets leaves out releases of indexers whose grabs are used
// up, except those grabFree reports can be prepared without a grab (their
// NZB is cached): an upload already prepared or measured stays on the list.
func filterBrowseGrabBudgets(result BrowseResult, allowances map[string]postgres.IndexerAllowance, grabFree func(id string) bool) BrowseResult {
	filtered := result
	filtered.Releases = make([]BrowseRelease, 0, len(result.Releases))
	for _, release := range result.Releases {
		// Limit 0 with Blocked is a disabled or unverified indexer: never kept.
		if allowance, ok := allowances[release.Indexer]; ok && allowance.Blocked && (grabFree == nil || allowance.Limit == 0 || !grabFree(release.ID)) {
			continue
		}
		filtered.Releases = append(filtered.Releases, release)
	}
	filtered.Providers = append([]BrowseProvider{}, result.Providers...)
	for i, provider := range filtered.Providers {
		// A provider still loading stays "deferred": the list is not
		// complete yet, whatever its grabs.
		if allowance, ok := allowances[provider.Name]; ok && allowance.Blocked && provider.State != "deferred" {
			filtered.Providers[i].State = "budget_exhausted"
		}
	}
	return filtered
}

// Only a pre-request pacing deferral is retried. A failed provider request,
// long cooldown or exhausted daily budget is returned without another grab.
func retryBrowseRetrieval(ctx context.Context, fetch func() (newznab.NZBPackage, error)) (newznab.NZBPackage, error) {
	for attempt := 0; ; attempt++ {
		body, err := fetch()
		var pacing indexers.CooldownError
		if err == nil || attempt >= 2 || !errors.As(err, &pacing) || !waitBrowsePacing(ctx, err) {
			return body, err
		}
	}
}

// downloadCacheKey is a choice's NZB cache key: the indexer, its settings and
// the exact upload.
func downloadCacheKey(choice browseChoice) string {
	return fmt.Sprintf("%s|%v|%s|%s", choice.integration.ID, postgres.IntegrationFingerprint(choice.integration), choice.observation.NativeGUID, choice.locator)
}

// grabFree reports a listed release whose NZB is cached: preparing it needs no
// grab, so an indexer at its limit does not hide it.
func (s *BrowseService) grabFree(id string) bool {
	if s.NZBCache == nil {
		return false
	}
	s.mu.Lock()
	choice, ok := s.choices[id]
	s.mu.Unlock()
	return ok && s.NZBCache.Has(downloadCacheKey(choice))
}

// ErrGrabsUsedUp is a download that would need a grab from an indexer whose
// grabs are used up.
var ErrGrabsUsedUp = errors.New("indexer grab budget is used up")

// grabsUsedUp reports whether an indexer's grab allowance is used up now.
func (s *BrowseService) grabsUsedUp(ctx context.Context, indexer string) (bool, error) {
	allowances, err := s.Search.Store.StreamingGrabAllowances(ctx, time.Now().UTC())
	if err != nil {
		return false, err
	}
	allowance, ok := allowances[indexer]
	if backgroundPreparation(ctx) != nil && (!ok || allowance.Blocked || allowance.Limit > 0 && allowance.Remaining*4 <= allowance.Limit) {
		return true, ErrBackgroundDeferred
	}
	return ok && allowance.Blocked && allowance.Limit > 0, nil
}

// withoutGrabs leaves out a grab-limited indexer's uploads that would need a
// grab, as soon as the indexer answers: they never count as the Danish result
// a search stops waiting for, nor toward the result cap.
func (s *BrowseService) withoutGrabs(local []browseCandidate, allowances map[string]postgres.IndexerAllowance) []browseCandidate {
	usable := make([]browseCandidate, 0, len(local))
	for _, candidate := range local {
		if allowance, ok := allowances[candidate.release.Indexer]; ok && allowance.Blocked &&
			(allowance.Limit == 0 || !s.NZBCache.Has(downloadCacheKey(candidate.choice))) {
			continue
		}
		usable = append(usable, candidate)
	}
	return usable
}
