package main

import (
	"context"
	"errors"

	"github.com/media-manager/media-manager/internal/adapters/seerr"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
)

type fallbackRepairMetadata struct {
	tmdb metadataservice.OptionalDiscovery
	plex metadataservice.OptionalDiscovery
}

func (f fallbackRepairMetadata) provider(ctx context.Context) (metadataservice.DiscoveryProvider, error) {
	if f.tmdb != nil && f.tmdb.Configured(ctx) {
		return f.tmdb, nil
	}
	if f.plex != nil && f.plex.Configured(ctx) {
		return f.plex, nil
	}
	return nil, errors.New("no metadata provider configured for unmanaged repair")
}

func (f fallbackRepairMetadata) Metadata(ctx context.Context, mediaType string, tmdbID int64) (seerr.Metadata, error) {
	provider, err := f.provider(ctx)
	if err != nil {
		return seerr.Metadata{}, err
	}
	return provider.Metadata(ctx, mediaType, tmdbID)
}

func (f fallbackRepairMetadata) SeasonMetadata(ctx context.Context, tmdbID int64, season int16) (seerr.SeasonMetadata, error) {
	provider, err := f.provider(ctx)
	if err != nil {
		return seerr.SeasonMetadata{}, err
	}
	return provider.SeasonMetadata(ctx, tmdbID, season)
}
