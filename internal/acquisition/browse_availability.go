package acquisition

import (
	"context"
	"errors"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
	"github.com/media-manager/media-manager/internal/indexers"
	"github.com/media-manager/media-manager/internal/postgres"
)

// Filter copies the slices: refreshing a viewer's budget must never mutate a
// cached result that another request is reading concurrently.
func filterBrowseGrabBudgets(result BrowseResult, allowances map[string]postgres.IndexerAllowance) BrowseResult {
	filtered := result
	filtered.Releases = make([]BrowseRelease, 0, len(result.Releases))
	for _, release := range result.Releases {
		if allowance, ok := allowances[release.Indexer]; ok && allowance.Blocked {
			continue
		}
		filtered.Releases = append(filtered.Releases, release)
	}
	filtered.Providers = append([]BrowseProvider{}, result.Providers...)
	for i, provider := range filtered.Providers {
		if allowance, ok := allowances[provider.Name]; ok && allowance.Blocked {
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
