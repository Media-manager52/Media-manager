package quicksetup

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

func hasDefaultRoot(roots []postgres.LibraryRoot, kind catalog.MediaKind) *postgres.LibraryRoot {
	for index := range roots {
		root := roots[index]
		if root.MediaKind == kind && root.Default && root.Enabled {
			return &roots[index]
		}
	}
	return nil
}

func rootForLibrary(roots []postgres.LibraryRoot, kind catalog.MediaKind, plexID, libraryKey string) *postgres.LibraryRoot {
	for index := range roots {
		root := &roots[index]
		// A 4K root may share the library (movies/2160p next to
		// movies/1080p); it is not the standard folder this step looks for.
		if root.MediaKind == kind && root.Edition != postgres.Edition4K && root.PlexInstanceID != nil && root.PlexInstanceID.String() == plexID && root.PlexLibraryID == libraryKey {
			return root
		}
	}
	return nil
}

func (service *Service) rootSteps(ctx context.Context, integrations []postgres.Integration, roots []postgres.LibraryRoot, apply bool) []Step {
	steps := make([]Step, len(kinds))
	pending := []int{}
	for index, plan := range kinds {
		steps[index] = Step{ID: plan.rootID}
		if existing := hasDefaultRoot(roots, plan.kind); existing != nil {
			steps[index].State, steps[index].Name = StateExists, existing.Name
			continue
		}
		pending = append(pending, index)
	}
	if len(pending) == 0 {
		return steps
	}
	block := func(reason, detail string) []Step {
		for _, index := range pending {
			steps[index].State, steps[index].Reason, steps[index].Detail = StateBlocked, reason, detail
		}
		return steps
	}
	plexIntegration := defaultIntegration(integrations, "plex")
	if plexIntegration == nil {
		return block(ReasonNoPlex, "")
	}
	plex, err := service.OpenPlex(ctx, *plexIntegration)
	if err != nil {
		return block(ReasonPlexUnreachable, err.Error())
	}
	sections, err := plex.Sections(ctx)
	if err != nil {
		return block(ReasonPlexUnreachable, err.Error())
	}
	altMount := defaultIntegration(integrations, "altmount")
	localSource := ""
	if altMount != nil {
		var config struct {
			LocalReadOnlyRoot string `json:"local_read_only_root"`
		}
		_ = json.Unmarshal(altMount.Config, &config)
		localSource = filepath.Clean(strings.TrimSpace(config.LocalReadOnlyRoot))
		if !filepath.IsAbs(localSource) {
			localSource = ""
		}
	}
	if localSource == "" {
		return block(ReasonNoAltMount, "")
	}
	source, proven, sourceErr := service.sourceVisibleRoot(ctx, plex, localSource, roots)

	for _, index := range pending {
		plan := kinds[index]
		step := &steps[index]
		section := chooseSection(sections, plan.plexType)
		if section == nil {
			service.newLibraryStep(ctx, plex, plexIntegration.ID, plan, step, localSource, roots, source, proven, sourceErr, apply)
			continue
		}
		step.Name = section.Title
		if existing := rootForLibrary(roots, plan.kind, plexIntegration.ID.String(), section.Key); existing != nil {
			// The library already has a folder that is just not the default;
			// a second one would duplicate it.
			step.State, step.Reason, step.Name = StateBlocked, ReasonRootNotDefault, existing.Name
			continue
		}
		// Plex lists a library's folders alphabetically, so the folder Media
		// Manager can write may be any of them.
		var plexPath, destination string
		err := errors.New("no standard folder")
		for _, location := range standardLocations(*section) {
			plexPath = path.Clean(location)
			if destination, err = service.proveDestination(ctx, plex, plan.kind, plexPath, localSource, roots); err == nil {
				break
			}
		}
		if err != nil {
			step.State, step.Reason, step.Detail = StateBlocked, ReasonFolderNotShared, plexPath
			continue
		}
		if sourceErr != nil {
			step.State, step.Reason, step.Detail = StateBlocked, ReasonSourceNotVisible, localSource
			continue
		}
		plexID := plexIntegration.ID
		root := postgres.LibraryRoot{MediaKind: plan.kind, Name: section.Title, DestinationRoot: destination, PlexVisibleRoot: plexPath, SourceVisibleRoot: source, PlexInstanceID: &plexID, PlexLibraryID: section.Key, Default: true, Enabled: true, Edition: postgres.EditionStandard}
		provenCopy := proven
		step.SourceProven = &provenCopy
		if !apply {
			step.State, step.Root = StateCreate, &root
			continue
		}
		created, err := service.Store.CreateLibraryRoot(ctx, root)
		if err != nil {
			step.State, step.Reason, step.Detail = StateBlocked, "create_failed", err.Error()
			continue
		}
		step.State, step.Root = StateCreated, &created
	}
	return steps
}
