package adoptionexec

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"uuid"

	"github.com/media-manager/media-manager/internal/adapters/plex"
	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/postgres"
)

type PlexClient interface {
	Refresh(context.Context, string, string) error
	Confirm(context.Context, plex.Expected) (plex.Confirmation, error)
	ConfirmSeries(context.Context, plex.ExpectedSeries) ([]plex.Confirmation, error)
}

type PlexClientFactory func(postgres.Integration) (PlexClient, error)

type MediaInfoProbe interface {
	Inspect(context.Context, string) (mediainfo.Evidence, error)
}

type Service struct {
	Store          *postgres.Store
	PlexClientFor  PlexClientFactory
	MediaInfoProbe MediaInfoProbe
}

type executionFailure struct{ phase string }

func (failure executionFailure) Error() string { return "adoption " + failure.phase + " failed" }

func (service *Service) HandleExecute(ctx context.Context, event postgres.OutboxEvent) error {
	current, err := service.Store.AdoptionExecutionContext(ctx, event.AggregateID)
	if errors.Is(err, postgres.ErrConcurrentModification) || errors.Is(err, postgres.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	rootPaths, err := executionRoots(current)
	if err != nil {
		return service.fail(current, nil, executionFailure{phase: "preflight"})
	}
	operations := current.Operations
	if len(operations) == 0 {
		planned, planErr := buildOperations(ctx, current, rootPaths)
		if planErr != nil {
			return service.fail(current, nil, executionFailure{phase: "preflight"})
		}
		operations, err = service.Store.PrepareAdoptionOperations(ctx, current.Batch.ID, planned)
		if err != nil {
			return err
		}
	}
	if err := applyOperations(ctx, service.Store, rootPaths, operations); err != nil {
		return service.rollbackAndFail(ctx, current, rootPaths, "filesystem operation")
	}
	if service.MediaInfoProbe == nil {
		return service.rollbackAndFail(ctx, current, rootPaths, "media-info configuration")
	}
	if err := captureMediaInfo(ctx, service.Store, service.MediaInfoProbe, rootPaths, operations); err != nil {
		return service.rollbackAndFail(ctx, current, rootPaths, "media-info inspection")
	}
	if service.PlexClientFor == nil {
		return service.rollbackAndFail(ctx, current, rootPaths, "Plex client configuration")
	}
	refreshed := map[string]bool{}
	for _, item := range current.Items {
		key := item.Plex.ID.String() + "\x00" + item.Root.PlexLibraryID
		if refreshed[key] {
			continue
		}
		client, err := service.PlexClientFor(item.Plex)
		if err != nil || client.Refresh(ctx, item.Root.PlexLibraryID, item.Root.PlexVisibleRoot) != nil {
			return service.rollbackAndFail(ctx, current, rootPaths, "Plex refresh")
		}
		refreshed[key] = true
	}
	return service.Store.QueueAdoptionPlexConfirmation(ctx, current.Batch.ID, time.Now().UTC())
}

func (service *Service) HandlePlexConfirm(ctx context.Context, event postgres.OutboxEvent) error {
	current, err := service.Store.AdoptionExecutionContext(ctx, event.AggregateID)
	if errors.Is(err, postgres.ErrConcurrentModification) || errors.Is(err, postgres.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.Batch.ExecutionDeadline == nil || !time.Now().UTC().Before(*current.Batch.ExecutionDeadline) {
		return service.rollbackExpired(ctx, current)
	}
	if service.PlexClientFor == nil {
		return executionFailure{phase: "Plex client configuration"}
	}
	for _, item := range current.Items {
		if current.ConfirmedItems[item.Item.ID] {
			continue
		}
		client, err := service.PlexClientFor(item.Plex)
		if err != nil {
			return err
		}
		guids := plexGUIDs(item.Media)
		if len(guids) == 0 {
			return executionFailure{phase: "Plex identity verification"}
		}
		visiblePath := filepath.Join(item.Root.PlexVisibleRoot, item.Item.ProposedRelative)
		if item.Media.Kind == catalog.KindMovie {
			confirmation, err := client.Confirm(ctx, plex.Expected{LibraryKey: item.Root.PlexLibraryID, Title: item.Media.Title, PlexVisiblePath: visiblePath, ProviderGUIDs: guids})
			if err != nil {
				return err
			}
			persisted := postgres.AdoptionPlexConfirmation{ItemID: item.Item.ID, ObservedPath: filepath.Clean(confirmation.Path), RatingKey: confirmation.RatingKey, ProviderGUID: confirmation.ProviderGUID, ConfirmedAt: confirmation.ConfirmedAt}
			if err := service.Store.RecordAdoptionPlexConfirmation(ctx, current.Batch.ID, persisted); err != nil {
				return err
			}
			continue
		}
		seriesConfirmations, err := client.ConfirmSeries(ctx, plex.ExpectedSeries{LibraryKey: item.Root.PlexLibraryID, Title: item.Media.Title, PlexVisiblePaths: []string{visiblePath}, ExpectedEpisodes: map[string][]plex.EpisodeLeaf{}, ProviderGUIDs: guids})
		if err != nil {
			return err
		}
		if len(seriesConfirmations) != 1 {
			return plex.ErrNotConfirmed
		}
		confirmation := seriesConfirmations[0]
		persisted := postgres.AdoptionPlexConfirmation{ItemID: item.Item.ID, ObservedPath: filepath.Clean(confirmation.Path), RatingKey: confirmation.RatingKey, ProviderGUID: confirmation.ProviderGUID, ConfirmedAt: confirmation.ConfirmedAt}
		if err := service.Store.RecordAdoptionPlexConfirmation(ctx, current.Batch.ID, persisted); err != nil {
			return err
		}
	}
	return service.Store.CompleteAdoptionExecution(ctx, current.Batch.ID, nil, time.Now().UTC())
}

func (service *Service) rollbackAndFail(ctx context.Context, current postgres.AdoptionExecutionContext, rootPaths map[uuid.UUID]string, phase string) error {
	// Detach from a canceled handler context so a SIGTERM or timeout during an
	// adoption move still rolls back completed filesystem operations (S16).
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	latest, err := service.Store.ListAdoptionOperations(rollbackCtx, current.Batch.ID)
	if err != nil {
		return err
	}
	if rollbackErr := rollbackOperations(rollbackCtx, service.Store, rootPaths, latest); rollbackErr != nil {
		phase += " with incomplete rollback"
	}
	return service.fail(current, latest, executionFailure{phase: phase})
}

func (service *Service) rollbackExpired(ctx context.Context, current postgres.AdoptionExecutionContext) error {
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	rootPaths, rootErr := executionRoots(current)
	rollbackErr := rootErr
	if rootErr == nil {
		rollbackErr = rollbackOperations(rollbackCtx, service.Store, rootPaths, current.Operations)
	}
	if service.PlexClientFor != nil {
		for _, item := range current.Items {
			if client, err := service.PlexClientFor(item.Plex); err == nil {
				_ = client.Refresh(rollbackCtx, item.Root.PlexLibraryID, item.Root.PlexVisibleRoot)
			}
		}
	}
	phase := "Plex confirmation deadline"
	if rollbackErr != nil {
		phase += " with incomplete rollback"
	}
	return service.fail(current, current.Operations, executionFailure{phase: phase})
}

func (service *Service) fail(current postgres.AdoptionExecutionContext, _ []postgres.AdoptionOperation, failure error) error {
	detail := "adoption execution failed"
	var scoped executionFailure
	if errors.As(failure, &scoped) {
		detail = scoped.phase + " failed"
	}
	failContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := service.Store.FailAdoptionExecution(failContext, current.Batch.ID, detail, time.Now().UTC()); err != nil {
		return err
	}
	return nil
}
