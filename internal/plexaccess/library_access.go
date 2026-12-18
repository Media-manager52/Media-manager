package plexaccess

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/plex"
)

// libraryChange adds folder to the first ordinary (non-4K) library of the
// kind, or creates a library for it. Its Kind is "" when nothing is needed.
func libraryChange(sections []plex.Section, kind, purpose, folder string) Change {
	for _, section := range sections {
		if section.Type != kind || strings.Contains(strings.ToLower(section.Title), "4k") {
			continue
		}
		for _, location := range section.Locations {
			if location.Path == folder {
				return Change{}
			}
		}
		return Change{Kind: ChangeAddLibraryPath, Purpose: purpose, Path: folder, Library: section.Title}
	}
	name := map[string]string{"movie": "Film", "show": "Serier"}[kind]
	return Change{Kind: ChangeCreateLibrary, Purpose: purpose, Path: folder, Library: name}
}

func (fixer Fixer) applyLibrary(ctx context.Context, client *Plex, change Change) error {
	if change.Kind == "" {
		return nil
	}
	if *client == nil {
		opened, err := fixer.Plex(ctx)
		if err != nil {
			return err
		}
		*client = opened
	}
	kind := map[string]string{PurposeMovies: "movie", PurposeTV: "show"}[change.Purpose]
	if change.Kind == ChangeCreateLibrary {
		return (*client).CreateSection(ctx, kind, change.Library, defaultLibraryLanguage, change.Path)
	}
	// Read the library again: it is changed with its current folders.
	sections, err := (*client).Sections(ctx)
	if err != nil {
		return err
	}
	for _, section := range sections {
		if section.Type == kind && section.Title == change.Library {
			return (*client).AddLocation(ctx, section, change.Path)
		}
	}
	return fmt.Errorf("the Plex library %q is gone", change.Library)
}

// waitForPlex waits until Plex's new container runs and its API answers.
func (fixer Fixer) waitForPlex(ctx context.Context, name string, client Plex) error {
	sleep := fixer.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, wait time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				return nil
			}
		}
	}
	healthyTimeout, apiTimeout := fixer.HealthyTimeout, fixer.APITimeout
	if healthyTimeout <= 0 {
		healthyTimeout = 3 * time.Minute
	}
	if apiTimeout <= 0 {
		apiTimeout = 2 * time.Minute
	}
	deadline := time.Now().Add(healthyTimeout)
	for {
		container, err := fixer.Cosmos.Container(ctx, name)
		if err == nil && container.Healthy() {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("Plex did not start again within " + healthyTimeout.String() + "; look at it in Cosmos")
		}
		if err := sleep(ctx, 3*time.Second); err != nil {
			return err
		}
	}
	if client == nil {
		return nil
	}
	deadline = time.Now().Add(apiTimeout)
	for {
		if _, err := client.Sections(ctx); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("Plex runs again but does not answer yet; try again in a minute")
		}
		if err := sleep(ctx, 3*time.Second); err != nil {
			return err
		}
	}
}
