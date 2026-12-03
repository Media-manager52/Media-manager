package acquisition

import (
	"context"

	"github.com/media-manager/media-manager/internal/adapters/newznab"
)

func (s *BrowseService) downloadChoice(ctx context.Context, choice browseChoice, cfg indexerConfig, guard func(context.Context) error) (newznab.NZBPackage, error) {
	if choice.integration.Kind == "oldboys" {
		client, err := newOldBoysClient(ctx, s.Search.Store, s.Search.Scheduler, s.Search.OldBoysCredentials, choice.integration, s.Search.Transport)
		if err != nil {
			return newznab.NZBPackage{}, err
		}
		return retryBrowseRetrieval(ctx, func() (newznab.NZBPackage, error) {
			return client.GetNZBPackageGuarded(ctx, choice.observation.NativeGUID, guard)
		})
	}
	client, err := s.client(choice.integration, cfg)
	if err != nil {
		return newznab.NZBPackage{}, err
	}
	native, err := newznab.RetrievalID(choice.observation.NativeGUID, cfg.BaseURL)
	if err != nil {
		return newznab.NZBPackage{}, err
	}
	return retryBrowseRetrieval(ctx, func() (newznab.NZBPackage, error) {
		return client.GetNZBPackageFromLocatorGuarded(ctx, native, choice.locator, guard)
	})
}
