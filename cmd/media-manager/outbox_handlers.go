package main

import (
	"context"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/adapters/mdblist"
	"github.com/media-manager/media-manager/internal/adoptionexec"
	"github.com/media-manager/media-manager/internal/backups"
	"github.com/media-manager/media-manager/internal/intake"
	"github.com/media-manager/media-manager/internal/mediainfo"
	metadataservice "github.com/media-manager/media-manager/internal/metadata"
	"github.com/media-manager/media-manager/internal/notifications"
	"github.com/media-manager/media-manager/internal/platform"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/publication"
	"github.com/media-manager/media-manager/internal/recycle"
)

// coreOutboxHandlers maps only the core platform events that run independently
// of acquisition and Plex workflows (backups and notification deliveries).
func coreOutboxHandlers(deps background) map[string]platform.Handler {
	notificationService := &notifications.Service{Store: deps.Store, ResolveSecret: deps.ResolveSecret}
	backupService := &backups.Service{Store: deps.Store, Directory: deps.Backup.Directory, ResolveSecret: requiredSecret, Offsite: deps.Backup.Offsite, OffsitePrefix: deps.Backup.OffsitePrefix}
	return map[string]platform.Handler{
		"notification.deliver_requested": notificationService.Handle,
		"backup.create_requested":        backupService.Handle,
		"backup.offsite_requested":       backupService.HandleOffsite,
	}
}

// outboxHandlers maps every outbox event to the service that handles it.
func outboxHandlers(deps background) (map[string]platform.Handler, *acquisition.SearchService, error) {
	store, resolveSecret, metadata := deps.Store, deps.ResolveSecret, deps.Metadata
	handlers := map[string]platform.Handler{}
	searchService := &acquisition.SearchService{Store: store, Scheduler: deps.Scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: deps.OldBoysCredentials}
	handlers["workflow.search_requested"] = searchService.Handle
	handlers["workflow.discovery_rescan_requested"] = searchService.HandleDiscovery
	retrievalService := &acquisition.RetrievalService{Store: store, Scheduler: deps.Scheduler, ResolveSecret: resolveSecret, OldBoysCredentials: deps.OldBoysCredentials}
	handlers["release.retrieve_requested"] = retrievalService.Handle
	mediaInfoProbe := mediainfo.NewProbe()
	altMountReconciler := &acquisition.AltMountReconcileService{Store: store, ResolveSecret: resolveSecret, MediaInfoProbe: mediaInfoProbe, EpisodeRuntimes: metadata.TMDB}
	handlers["altmount.reconcile_requested"] = altMountReconciler.Handle
	handlers["altmount.output_reverify_requested"] = altMountReconciler.HandleRetainedOutputReverification
	handlers["altmount.movie_reinspect_requested"] = altMountReconciler.HandleRetainedMovieInspection
	publicationService := &publication.Service{Store: store}
	handlers["library.publish_requested"] = publicationService.Handle
	handlers["library.displaced_remove_requested"] = publicationService.HandleDisplacedRemoval
	plexService := &publication.PlexService{Store: store, ResolveSecret: resolveSecret}
	altMountRepair := &acquisition.AltMountRepairService{Store: store, ResolveSecret: resolveSecret, PlexClientFor: plexService.ClientFor, Metadata: metadata.Service}
	if deps.Seerr.Enabled && deps.Seerr.Client != nil {
		altMountRepair.Seerr = deps.Seerr.Client
	} else {
		altMountRepair.Seerr = fallbackRepairMetadata{tmdb: metadata.TMDB, plex: metadata.Plex}
	}
	handlers["altmount.repair_sweep_requested"] = altMountRepair.HandleSweep
	handlers["library.unmanaged_broken_remove_requested"] = altMountRepair.HandleUnmanagedRemoval
	handlers["plex.scan_requested"] = plexService.HandleScan
	handlers["plex.confirm_requested"] = plexService.HandleConfirm
	handlers["plex.recycle_refresh_requested"] = plexService.HandleRecycleRefresh
	handlers["plex.folder_refresh_requested"] = plexService.HandleFolderRefresh
	handlers["media.relocation_resume_requested"] = store.ResumeMediaRelocation
	handlers["plex.displaced_refresh_requested"] = plexService.HandleDisplacedRefresh
	handlers["plex.adopted_restore_confirm_requested"] = plexService.HandleAdoptedRestoreConfirm
	adoptionService := &adoptionexec.Service{Store: store, MediaInfoProbe: mediaInfoProbe, PlexClientFor: func(integration postgres.Integration) (adoptionexec.PlexClient, error) {
		return plexService.ClientFor(integration)
	}}
	handlers["adoption.execute_requested"] = adoptionService.HandleExecute
	handlers["adoption.plex_confirm_requested"] = adoptionService.HandlePlexConfirm
	recycleService := &recycle.Service{Store: store}
	handlers["recycle.move_requested"] = recycleService.HandleMove
	handlers["recycle.restore_requested"] = recycleService.HandleRestore
	handlers["recycle.purge_requested"] = recycleService.HandlePurge
	handlers["workflow.transitioned"] = func(context.Context, postgres.OutboxEvent) error { return nil }
	// Followed MDBList lists are read on their own lane: a read only calls
	// mdblist.com and TMDB and queues searches, so it never holds up the
	// main worker that keeps indexer pacing.
	mdbListClient, err := mdblist.New("", nil)
	if err != nil {
		return nil, nil, err
	}
	importListService := &intake.ImportListService{Store: store, Lists: mdbListClient, MetadataEnricher: metadata.Service, PlexTitles: intake.PlexTitlesFromRoots(store, plexService.ClientFor), Discovery: func(ctx context.Context) (metadataservice.DiscoveryProvider, bool) {
		if deps.Seerr.Client != nil {
			return deps.Seerr.Client, true
		}
		if metadata.TMDB.Configured(ctx) {
			return metadata.TMDB, true
		}
		if metadata.Plex.Configured(ctx) {
			return metadata.Plex, true
		}
		return nil, false
	}}
	handlers["import_list.sync_requested"] = importListService.Handle
	if deps.Seerr.Enabled {
		service := &intake.SeerrService{Client: deps.Seerr.Client, Store: store, InstanceID: deps.Seerr.InstanceID, MetadataEnricher: metadata.Service}
		handlers["seerr.reconcile"] = service.Handle
		statusService := &intake.SeerrStatusService{Client: deps.Seerr.Client, Store: store, InstanceID: deps.Seerr.InstanceID}
		handlers["seerr.status_sync_requested"] = statusService.Handle
	}
	return handlers, searchService, nil
}
