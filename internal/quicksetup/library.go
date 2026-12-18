package quicksetup

import (
	"context"
	"path"
	"path/filepath"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

// newLibraryStep handles a kind Plex has no library for. When Plex sees
// Media Manager's own library folder at the same path (as a Plex installed
// with Media Manager does), the Plex library is created with that folder;
// otherwise the step is blocked.
func (service *Service) newLibraryStep(ctx context.Context, plex Plex, plexID uuid.UUID, plan kindPlan, step *Step, localSource string, roots []postgres.LibraryRoot, source string, proven bool, sourceErr error, apply bool) {
	step.State, step.Reason = StateBlocked, ReasonNoPlexLibrary
	creator, canCreate := plex.(PlexLibraryCreator)
	folder := service.LibraryFolder(plan.kind)
	if !canCreate || folder == "" {
		return
	}
	plexPath := filepath.ToSlash(folder)
	destination, err := service.proveDestination(ctx, plex, plan.kind, plexPath, localSource, roots)
	if err != nil || destination != folder {
		return
	}
	if sourceErr != nil {
		step.Reason, step.Detail = ReasonSourceNotVisible, localSource
		return
	}
	name := newLibraryNames[plan.plexType]
	root := postgres.LibraryRoot{MediaKind: plan.kind, Name: name, DestinationRoot: destination, PlexVisibleRoot: plexPath, SourceVisibleRoot: source, PlexInstanceID: &plexID, Default: true, Enabled: true, Edition: postgres.EditionStandard}
	provenCopy := proven
	step.Name, step.SourceProven, step.CreatesPlexLibrary, step.Reason = name, &provenCopy, true, ""
	if !apply {
		step.State, step.Root = StateCreate, &root
		return
	}
	step.State = StateBlocked
	if err := creator.CreateSection(ctx, plan.plexType, name, newLibraryLanguage, plexPath); err != nil {
		step.Reason, step.Detail = "create_failed", err.Error()
		return
	}
	sections, err := plex.Sections(ctx)
	if err != nil {
		step.Reason, step.Detail = "create_failed", err.Error()
		return
	}
	for _, section := range sections {
		if section.Type != plan.plexType {
			continue
		}
		for _, location := range section.Locations {
			if path.Clean(location) == plexPath {
				root.PlexLibraryID = section.Key
			}
		}
	}
	if root.PlexLibraryID == "" {
		step.Reason, step.Detail = "create_failed", "Plex did not list the new library"
		return
	}
	created, err := service.Store.CreateLibraryRoot(ctx, root)
	if err != nil {
		step.Reason, step.Detail = "create_failed", err.Error()
		return
	}
	step.State, step.Root = StateCreated, &created
}
