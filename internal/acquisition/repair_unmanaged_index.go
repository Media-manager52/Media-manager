package acquisition

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/plex"
	"github.com/media-manager/media-manager/internal/postgres"
)

// unmanagedLink is a library symlink that points into AltMount, found in one
// folder of a library root's Plex library.
type unmanagedLink struct {
	Root         postgres.LibraryRoot
	Location     string // the library folder as this container sees it
	PlexLocation string // the same folder as Plex sees it
	Relative     string
	Target       string
}

// pathPair translates a Plex-visible folder prefix to the container prefix.
type pathPair struct{ plex, container string }

// rootPathPairs derives Plex-to-container prefix translations from library
// roots whose Plex-visible and container folders share their final
// components (for example /media/Serier and /srv/media/Serier).
func rootPathPairs(roots []postgres.LibraryRoot) []pathPair {
	pairs := []pathPair{}
	for _, root := range roots {
		plexPath, containerPath := filepath.Clean(root.PlexVisibleRoot), filepath.Clean(root.DestinationRoot)
		for filepath.Base(plexPath) == filepath.Base(containerPath) && plexPath != "/" && containerPath != "/" {
			plexPath, containerPath = filepath.Dir(plexPath), filepath.Dir(containerPath)
		}
		if plexPath != filepath.Clean(root.PlexVisibleRoot) {
			pairs = append(pairs, pathPair{plex: plexPath, container: containerPath})
		}
	}
	return pairs
}

func translatePlexPath(pairs []pathPair, plexPath string) (string, bool) {
	plexPath = filepath.Clean(plexPath)
	best, found := "", false
	bestLength := -1
	for _, pair := range pairs {
		if plexPath == pair.plex || strings.HasPrefix(plexPath, strings.TrimSuffix(pair.plex, "/")+"/") {
			if len(pair.plex) > bestLength {
				best, found, bestLength = filepath.Join(pair.container, strings.TrimPrefix(plexPath, pair.plex)), true, len(pair.plex)
			}
		}
	}
	return best, found
}

// unmanagedLinkIndex maps an AltMount-relative file path to the library
// symlinks that point at it. It walks every folder of every enabled library
// root's Plex library (a Plex library can list folders that are not Media
// Manager roots), translated to this container's paths.
func (service *AltMountRepairService) unmanagedLinkIndex(ctx context.Context) (map[string][]unmanagedLink, error) {
	roots, err := service.Store.ListLibraryRoots(ctx)
	if err != nil {
		return nil, err
	}
	pairs := rootPathPairs(roots)
	sections := map[string][]plex.Section{}
	index := map[string][]unmanagedLink{}
	walked := map[string]bool{}
	for _, root := range roots {
		if !root.Enabled || root.PlexLibraryID == "" || root.PlexInstanceID == nil || !filepath.IsAbs(root.SourceVisibleRoot) {
			continue
		}
		plexKey := root.PlexInstanceID.String()
		if _, cached := sections[plexKey]; !cached {
			integration, integrationErr := service.Store.Integration(ctx, *root.PlexInstanceID)
			if integrationErr != nil {
				return nil, integrationErr
			}
			client, clientErr := service.PlexClientFor(integration)
			if clientErr != nil {
				return nil, clientErr
			}
			if sections[plexKey], err = client.Sections(ctx); err != nil {
				return nil, err
			}
		}
		locations := map[string]string{filepath.Clean(root.PlexVisibleRoot): filepath.Clean(root.DestinationRoot)}
		for _, section := range sections[plexKey] {
			if section.Key != root.PlexLibraryID {
				continue
			}
			for _, location := range section.Locations {
				if container, ok := translatePlexPath(pairs, location.Path); ok {
					locations[filepath.Clean(location.Path)] = container
				}
			}
		}
		if err := collectRootLinks(index, walked, roots, root, locations); err != nil {
			return nil, err
		}
	}
	return index, nil
}

// collectRootLinks adds every AltMount symlink in a root's library folders to
// the index. One Plex library can hold several Media Manager roots, for
// example movies/1080p (standard) and movies/2160p (4K), which Plex shows as
// two versions of one film. A folder that belongs to another root is left to
// that root, so a broken 4K file is never repaired as the standard edition.
func collectRootLinks(index map[string][]unmanagedLink, walked map[string]bool, roots []postgres.LibraryRoot, root postgres.LibraryRoot, locations map[string]string) error {
	sourcePrefix := filepath.Clean(root.SourceVisibleRoot) + string(filepath.Separator)
	for plexLocation, location := range locations {
		if walked[location] || otherRootOwns(roots, root, location) {
			continue
		}
		walked[location] = true
		walkErr := filepath.WalkDir(location, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() && path != location && otherRootOwns(roots, root, path) {
				return filepath.SkipDir
			}
			if entry.Type()&fs.ModeSymlink == 0 {
				return nil
			}
			target, readErr := os.Readlink(path)
			if readErr != nil || !strings.HasPrefix(target, sourcePrefix) {
				return nil
			}
			relative, relErr := filepath.Rel(location, path)
			if relErr != nil {
				return nil
			}
			key := strings.TrimPrefix(target, sourcePrefix)
			index[key] = append(index[key], unmanagedLink{Root: root, Location: location, PlexLocation: plexLocation, Relative: relative, Target: target})
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
			return walkErr
		}
	}
	return nil
}

// otherRootOwns reports whether path (as this container sees it) lies in the
// folder of a different enabled library root: the root whose folder is the
// closest parent of path owns it. A path outside every root's folder (another
// folder of the same Plex library) belongs to no other root.
func otherRootOwns(roots []postgres.LibraryRoot, root postgres.LibraryRoot, path string) bool {
	path = filepath.Clean(path)
	owner, best := root.ID, -1
	for _, candidate := range roots {
		if !candidate.Enabled || !filepath.IsAbs(candidate.DestinationRoot) {
			continue
		}
		folder := filepath.Clean(candidate.DestinationRoot)
		if (path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, string(filepath.Separator))+string(filepath.Separator))) && len(folder) > best {
			owner, best = candidate.ID, len(folder)
		}
	}
	return best >= 0 && owner != root.ID
}

var trailingTag = regexp.MustCompile(`(?:[ ._-]*\[[^\]]*\])+$`)

// releaseTitleFromPath returns the release name of an AltMount file: its
// folder name without local tags such as "[DRI-PROOF-AUDIO]".
func releaseTitleFromPath(path string) string {
	folder := filepath.Base(filepath.Dir(path))
	if folder == "." || folder == "/" {
		folder = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return strings.TrimSpace(trailingTag.ReplaceAllString(folder, ""))
}
