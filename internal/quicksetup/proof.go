package quicksetup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

// proveDestination finds the folder Media Manager writes that Plex sees at
// plexPath, by marker folders. Every marker is removed before it returns.
func (service *Service) proveDestination(ctx context.Context, plex Plex, kind catalog.MediaKind, plexPath, localSource string, roots []postgres.LibraryRoot) (string, error) {
	candidates := service.destinationCandidates(kind, plexPath, localSource, roots)
	if len(candidates) == 0 {
		return "", errors.New("no candidate folder")
	}
	token, err := randomHex()
	if err != nil {
		return "", err
	}
	type marker struct{ folder, name string }
	var markers []marker
	defer func() {
		for _, item := range markers {
			_ = os.Remove(filepath.Join(item.folder, item.name))
		}
	}()
	for index, candidate := range candidates {
		name := markerPrefix + token + "-" + strconv.Itoa(index)
		if err := os.Mkdir(filepath.Join(candidate, name), 0o755); err != nil {
			continue
		}
		markers = append(markers, marker{candidate, name})
	}
	if len(markers) == 0 {
		return "", errors.New("Media Manager cannot write any candidate folder")
	}
	browseCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	listed, err := plex.Browse(browseCtx, plexPath)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, entry := range listed {
		seen[path.Base(entry)] = true
	}
	for _, item := range markers {
		if seen[item.name] {
			return item.folder, nil
		}
	}
	return "", errors.New("Plex does not see any folder Media Manager can write")
}

// sourceVisibleRoot finds where Plex sees AltMount's files: the folders
// Media Manager sees in localSource must be the folders Plex lists there.
// proven is false when localSource is empty and the path could only be
// confirmed to exist for Plex.
func (service *Service) sourceVisibleRoot(ctx context.Context, plex Plex, localSource string, roots []postgres.LibraryRoot) (string, bool, error) {
	entries, err := os.ReadDir(localSource)
	if err != nil {
		return "", false, err
	}
	local := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			local[entry.Name()] = true
		}
	}
	extra := service.SourceCandidates
	if extra == nil {
		extra = defaultSourceCandidates
	}
	candidates := []string{}
	add := func(candidate string) {
		candidate = path.Clean(candidate)
		for _, existing := range candidates {
			if existing == candidate {
				return
			}
		}
		candidates = append(candidates, candidate)
	}
	counts := map[string]int{}
	for _, root := range roots {
		counts[root.SourceVisibleRoot]++
	}
	known := make([]string, 0, len(counts))
	for value := range counts {
		known = append(known, value)
	}
	sort.SliceStable(known, func(i, j int) bool { return counts[known[i]] > counts[known[j]] })
	for _, value := range known {
		add(value)
	}
	add(filepath.ToSlash(localSource))
	// Where "Ret Plex" puts the folder when Plex uses the same place for
	// something else.
	add(path.Join("/media-manager", filepath.ToSlash(localSource)))
	for _, candidate := range extra {
		add(candidate)
	}
	for _, candidate := range candidates {
		browseCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		listed, err := plex.Browse(browseCtx, candidate)
		cancel()
		if err != nil {
			continue
		}
		names := map[string]bool{}
		for _, entry := range listed {
			names[path.Base(entry)] = true
		}
		if len(local) == 0 {
			continue
		}
		matched := true
		for name := range local {
			if !names[name] {
				matched = false
				break
			}
		}
		if matched {
			return candidate, true, nil
		}
	}
	if len(local) == 0 {
		// AltMount has no folders yet, so there is nothing to compare. Plex
		// must at least see a folder at the path Media Manager uses: its
		// parent lists it.
		candidate := filepath.ToSlash(localSource)
		browseCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		listed, err := plex.Browse(browseCtx, path.Dir(candidate))
		if err == nil {
			for _, entry := range listed {
				if path.Clean(entry) == candidate {
					return candidate, false, nil
				}
			}
		}
	}
	return "", false, errors.New("Plex does not see AltMount's folders")
}

func randomHex() (string, error) {
	var buffer [6]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buffer[:]), nil
}
