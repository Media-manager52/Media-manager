package acquisition

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/adapters/plex"
	"github.com/media-manager/media-manager/internal/postgres"
)

// sectionLocations maps every folder of a root's Plex library (as Plex sees
// it) to the same folder in this container.
func sectionLocations(ctx context.Context, client *plex.Client, root postgres.LibraryRoot, pairs []pathPair) (map[string]string, error) {
	locations := map[string]string{filepath.Clean(root.PlexVisibleRoot): filepath.Clean(root.DestinationRoot)}
	sections, err := client.Sections(ctx)
	if err != nil {
		return nil, err
	}
	for _, section := range sections {
		if section.Key != root.PlexLibraryID {
			continue
		}
		for _, location := range section.Locations {
			if container, ok := translatePlexPath(pairs, location.Path); ok {
				locations[filepath.Clean(location.Path)] = container
			}
		}
	}
	return locations, nil
}

// locateLibraryFile finds the library folder holding a file Plex reports and
// returns the file as a library link (without its target).
func locateLibraryFile(locations map[string]string, root postgres.LibraryRoot, plexFile string) (unmanagedLink, bool) {
	plexFile = filepath.Clean(plexFile)
	best := ""
	for plexLocation := range locations {
		if strings.HasPrefix(plexFile, strings.TrimSuffix(plexLocation, "/")+"/") && len(plexLocation) > len(best) {
			best = plexLocation
		}
	}
	if best == "" {
		return unmanagedLink{}, false
	}
	relative, err := filepath.Rel(best, plexFile)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") {
		return unmanagedLink{}, false
	}
	return unmanagedLink{Root: root, Location: locations[best], PlexLocation: best, Relative: relative}, true
}

func (service *AltMountRepairService) listCorrupted(ctx context.Context, integration postgres.Integration) ([]altmount.HealthItem, error) {
	var config altMountConfig
	if err := json.Unmarshal(integration.Config, &config); err != nil {
		return nil, err
	}
	client, err := newAltMountClient(config, integration.SecretRef, service.ResolveSecret, service.Transport)
	if err != nil {
		return nil, err
	}
	if _, err := client.Login(ctx); err != nil {
		return nil, err
	}
	return client.ListCorruptedFiles(ctx)
}
