// Package plexaccess gives Plex the folders Media Manager uses, through the
// Cosmos server both run on: AltMount's drive (with mount propagation, so
// Plex keeps it when AltMount restarts) and Media Manager's library folders,
// which are then added to Plex's libraries. It runs only when the owner asks
// and pastes a Cosmos API token, which is never stored.
package plexaccess

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/cosmos"
	"github.com/media-manager/media-manager/internal/adapters/plex"
)

// Cosmos is what the fix needs from Cosmos.
type Cosmos interface {
	Containers(ctx context.Context) ([]cosmos.ContainerSummary, error)
	Container(ctx context.Context, name string) (cosmos.Container, error)
	UpdateMounts(ctx context.Context, name string, mounts []cosmos.Mount, memory, nanoCPUs int64) error
}

// Plex is what the fix needs from Plex.
type Plex interface {
	Sections(ctx context.Context) ([]plex.Section, error)
	CreateSection(ctx context.Context, kind, name, language, folder string) error
	AddLocation(ctx context.Context, section plex.Section, folder string) error
}

// Purposes of a folder Plex must see.
const (
	PurposeAltMount = "altmount"
	PurposeMovies   = "movies"
	PurposeTV       = "tv"
)

// Need is one folder Plex must see, named by where Media Manager sees it.
type Need struct {
	Purpose string
	Path    string
}

// Request says what to fix.
type Request struct {
	// Self is Media Manager's own container (its hostname).
	Self string
	// PlexHost is the host of the Plex connection's address.
	PlexHost string
	// PlexContainer is the owner's choice when Plex's container is not
	// found by its address.
	PlexContainer string
	Needs         []Need
	Apply         bool
}

// Change kinds.
const (
	ChangeAddFolder        = "add_folder"       // Plex gets a folder it did not have
	ChangeSetPropagation   = "set_propagation"  // Plex's folder follows AltMount's restarts
	ChangeAddLibraryPath   = "add_library_path" // a Plex library gets Media Manager's folder
	ChangeCreateLibrary    = "create_library"   // a Plex library is created for the folder
	defaultLibraryLanguage = "da-DK"
)

// Change is one thing the fix does.
type Change struct {
	Kind    string `json:"kind"`
	Purpose string `json:"purpose"`
	// Path is where Plex sees the folder.
	Path    string `json:"path"`
	Library string `json:"library,omitempty"`
}

// Plan is what the fix does or did.
type Plan struct {
	PlexContainer string `json:"plex_container,omitempty"`
	// Candidates are Plex containers to choose from when the Plex
	// connection's address names none of them.
	Candidates []string `json:"candidates,omitempty"`
	Changes    []Change `json:"changes"`
	// PlexPaths is where Plex sees each folder after the fix.
	PlexPaths map[string]string `json:"plex_paths"`
	// Restart is true when Plex is recreated to get its folders.
	Restart bool `json:"restart"`
	Applied bool `json:"applied"`
}

// Fixer runs the fix.
type Fixer struct {
	Cosmos Cosmos
	// Plex opens the Plex connection; it is called only when libraries are
	// changed.
	Plex func(ctx context.Context) (Plex, error)
	// Sleep waits between checks; tests replace it.
	Sleep func(ctx context.Context, wait time.Duration) error
	// Timeouts for Plex to come back after it is recreated.
	HealthyTimeout time.Duration
	APITimeout     time.Duration
}

var (
	// ErrPlexNotFound means no container looks like Plex.
	ErrPlexNotFound = errors.New("no Plex container was found in Cosmos")
	// ErrChoosePlex means several containers look like Plex; Plan.Candidates
	// lists them.
	ErrChoosePlex = errors.New("several containers look like Plex; choose one")
)

// FolderError means a folder cannot be given to Plex automatically.
type FolderError struct{ Reason string }

func (err FolderError) Error() string { return err.Reason }

// Run plans the fix and, with Apply, carries it out.
func (fixer Fixer) Run(ctx context.Context, request Request) (Plan, error) {
	plan := Plan{Changes: []Change{}, PlexPaths: map[string]string{}}
	self, err := fixer.Cosmos.Container(ctx, request.Self)
	if err != nil {
		return plan, fmt.Errorf("Media Manager's own container: %w", err)
	}
	containers, err := fixer.Cosmos.Containers(ctx)
	if err != nil {
		return plan, err
	}
	name, candidates := findPlex(containers, self.ID, request.PlexHost, request.PlexContainer)
	if name == "" {
		plan.Candidates = candidates
		if len(candidates) > 0 {
			return plan, ErrChoosePlex
		}
		return plan, ErrPlexNotFound
	}
	plan.PlexContainer = name
	target, err := fixer.Cosmos.Container(ctx, name)
	if err != nil {
		return plan, err
	}
	mounts, err := target.MountList()
	if err != nil {
		return plan, err
	}
	mountsChanged := false
	for _, need := range request.Needs {
		plexPath, change, err := giveFolder(self, target, &mounts, need)
		if err != nil {
			return plan, err
		}
		plan.PlexPaths[need.Purpose] = plexPath
		if change != "" {
			plan.Changes = append(plan.Changes, Change{Kind: change, Purpose: need.Purpose, Path: plexPath})
			mountsChanged = true
		}
	}
	var plexClient Plex
	var sections []plex.Section
	libraryChanges := []Change{}
	for _, need := range request.Needs {
		kind := map[string]string{PurposeMovies: "movie", PurposeTV: "show"}[need.Purpose]
		if kind == "" {
			continue
		}
		if plexClient == nil {
			if plexClient, err = fixer.Plex(ctx); err != nil {
				return plan, err
			}
			if sections, err = plexClient.Sections(ctx); err != nil {
				return plan, err
			}
		}
		libraryChanges = append(libraryChanges, libraryChange(sections, kind, need.Purpose, plan.PlexPaths[need.Purpose]))
	}
	for _, change := range libraryChanges {
		if change.Kind != "" {
			plan.Changes = append(plan.Changes, change)
		}
	}
	plan.Restart = mountsChanged
	if !request.Apply || len(plan.Changes) == 0 {
		return plan, nil
	}
	if mountsChanged {
		if err := fixer.Cosmos.UpdateMounts(ctx, name, mounts, target.HostConfig.Memory, target.HostConfig.NanoCpus); err != nil {
			return plan, err
		}
		if err := fixer.waitForPlex(ctx, name, plexClient); err != nil {
			return plan, err
		}
	}
	for _, change := range libraryChanges {
		if err := fixer.applyLibrary(ctx, &plexClient, change); err != nil {
			return plan, err
		}
	}
	plan.Applied = true
	return plan, nil
}
