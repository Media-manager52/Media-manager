package quicksetup

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

func defaultIntegration(integrations []postgres.Integration, kind string) *postgres.Integration {
	var fallback *postgres.Integration
	for index := range integrations {
		item := &integrations[index]
		if item.Kind != kind || !item.Enabled {
			continue
		}
		if item.Default {
			return item
		}
		if fallback == nil {
			fallback = item
		}
	}
	return fallback
}

// standardLocation picks the library folder for standard copies: a Plex
// library can list a 1080p and a 2160p folder that Plex merges into versions
// of one title, and the 2160p one belongs to a 4K root, never the default.
// A library whose only folders are 4K folders has no standard location ("").
func standardLocation(section PlexSection) string {
	if locations := standardLocations(section); len(locations) > 0 {
		return locations[0]
	}
	return ""
}

// standardLocations is every standard (non-4K) folder of a library.
func standardLocations(section PlexSection) []string {
	var locations []string
	for _, location := range section.Locations {
		lower := strings.ToLower(location)
		if strings.HasPrefix(location, "/") && !strings.Contains(lower, "4k") && !strings.Contains(lower, "2160") {
			locations = append(locations, location)
		}
	}
	return locations
}

// chooseSection picks the first ordinary (non-4K) library of the type that
// has a standard (non-4K) folder; a 4K library is never made the default.
func chooseSection(sections []PlexSection, plexType string) *PlexSection {
	for index := range sections {
		section := &sections[index]
		if section.Type != plexType || standardLocation(*section) == "" || strings.Contains(strings.ToLower(section.Title), "4k") {
			continue
		}
		return section
	}
	return nil
}

// destinationCandidates lists folders Media Manager might know Plex's
// library folder as, best first.
func (service *Service) destinationCandidates(kind catalog.MediaKind, plexPath, localSource string, roots []postgres.LibraryRoot) []string {
	bases := service.Bases
	if bases == nil {
		bases = defaultBases
	}
	var candidates []string
	add := func(candidate string) {
		candidate = filepath.Clean(candidate)
		if !filepath.IsAbs(candidate) || within(candidate, localSource) {
			return
		}
		for _, existing := range candidates {
			if existing == candidate {
				return
			}
		}
		info, err := os.Stat(candidate)
		if err != nil || !info.IsDir() {
			return
		}
		candidates = append(candidates, candidate)
	}
	// Existing roots show how the two views differ.
	for _, root := range roots {
		if mapped, ok := mapPrefix(plexPath, root.PlexVisibleRoot, root.DestinationRoot); ok {
			add(mapped)
		}
	}
	parts := strings.Split(strings.Trim(plexPath, "/"), "/")
	for _, base := range append(append([]string{}, bases[kind]...), bases[""]...) {
		add(base)
		for take := 1; take <= 2 && take <= len(parts); take++ {
			add(filepath.Join(append([]string{base}, parts[len(parts)-take:]...)...))
		}
	}
	add(plexPath)
	return candidates
}

// mapPrefix maps path through the longest shared suffix of a known pair.
func mapPrefix(plexPath, knownPlex, knownDestination string) (string, bool) {
	plexParts := strings.Split(strings.Trim(path.Clean(knownPlex), "/"), "/")
	destinationParts := strings.Split(strings.Trim(filepath.Clean(knownDestination), "/"), "/")
	shared := 0
	for shared < len(plexParts)-1 && shared < len(destinationParts)-1 && plexParts[len(plexParts)-1-shared] == destinationParts[len(destinationParts)-1-shared] {
		shared++
	}
	if shared == 0 {
		return "", false
	}
	plexPrefix := "/" + strings.Join(plexParts[:len(plexParts)-shared], "/")
	destinationPrefix := "/" + strings.Join(destinationParts[:len(destinationParts)-shared], "/")
	if plexPath != plexPrefix && !strings.HasPrefix(plexPath, plexPrefix+"/") {
		return "", false
	}
	return filepath.Join(destinationPrefix, strings.TrimPrefix(plexPath, plexPrefix)), true
}

func within(candidate, root string) bool {
	if root == "" {
		return false
	}
	return candidate == root || strings.HasPrefix(candidate, strings.TrimSuffix(root, "/")+"/")
}

// LibraryFolder is the folder Media Manager is given for a kind's library,
// "" when it has none.
func (service *Service) LibraryFolder(kind catalog.MediaKind) string {
	bases := service.Bases
	if bases == nil {
		bases = defaultBases
	}
	for _, base := range bases[kind] {
		if info, err := os.Stat(base); err == nil && info.IsDir() {
			return base
		}
	}
	return ""
}
